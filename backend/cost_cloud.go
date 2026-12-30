package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	bceauth "github.com/baidubce/bce-sdk-go/auth"
	bce "github.com/baidubce/bce-sdk-go/http"
	"github.com/volcengine/volc-sdk-golang/base"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func productGroup(s string) string {
	switch strings.ToUpper(s) {
	case "BCC", "ECS":
		return "云服务器"
	case "EIP":
		return "公网 IP"
	case "BOS", "TOS":
		return "对象存储"
	case "CDS", "EBS":
		return "云盘"
	case "BLB", "CLB":
		return "负载均衡"
	case "RDS", "RDS_MYSQL", "RDS_POSTGRESQL":
		return "云数据库"
	case "CCE", "VKE":
		return "容器服务"
	}
	return s
}

type billRow map[string]any

func (r billRow) get(keys ...string) string {
	for _, k := range keys {
		if v := r[k]; v != nil && v != "" {
			return fmt.Sprint(v)
		}
	}
	return ""
}
func amount(v string) (int64, error) {
	if len(v) > 40 || strings.ContainsAny(v, "/eExX") {
		return 0, errors.New("金额格式异常")
	}
	x, ok := new(big.Rat).SetString(v)
	if !ok {
		return 0, errors.New("金额缺失或格式异常")
	}
	value, e := strconv.ParseInt(x.Mul(x, big.NewRat(1000000, 1)).FloatString(0), 10, 64)
	if e != nil {
		return 0, errors.New("金额超出范围")
	}
	return value, nil
}
func billTags(v any) map[string]string {
	tags := map[string]string{}
	if v == nil {
		return tags
	}
	s, ok := v.(string)
	if !ok {
		s = encoded(v)
	}
	if json.Unmarshal([]byte(s), &tags) == nil && tags != nil {
		return tags
	}
	tags = map[string]string{}
	var pairs []struct{ Key, Value, TagKey, TagValue string }
	if json.Unmarshal([]byte(s), &pairs) == nil {
		for _, p := range pairs {
			if p.Key != "" {
				tags[p.Key] = p.Value
			} else if p.TagKey != "" {
				tags[p.TagKey] = p.TagValue
			}
		}
		return tags
	}
	for _, entry := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(";,，；|\n", r) }) {
		k, val, ok := strings.Cut(entry, "=")
		if !ok {
			k, val, ok = strings.Cut(entry, ":")
		}
		if ok && strings.TrimSpace(k) != "" {
			tags[strings.TrimSpace(k)] = strings.TrimSpace(val)
		} else if strings.TrimSpace(entry) != "" {
			tags["原始标签"] = s
		}
	}
	return tags
}
func normalizeBill(r billRow, baidu, share bool) (CostLine, error) {
	var l CostLine
	if currency := r.get("Currency", "currency"); currency != "" && currency != "CNY" && currency != "RMB" && currency != "人民币" {
		return l, errors.New("发现非人民币账单，未合并")
	}
	l.SKU = r.get("serviceType", "Product", "ProductZh", "serviceTypeName")
	if l.SKU == "" {
		return l, errors.New("缺少云产品")
	}
	l.Product = productGroup(l.SKU)
	l.Native = r.get("instanceId", "InstanceNo", "ResourceID", "shortId")
	l.Name = r.get("instanceName", "InstanceName")
	l.Bill = r.get("billId", "BillDetailId", "CostID", "BillID", "orderId")
	l.Region = r.get("region", "Region")
	l.Owner = r.get("accountId", "OwnerID")
	l.Payer = r.get("PayerID")
	l.Category = r.get("orderTypeDesc", "BillCategory", "orderType")
	l.Mode = r.get("productType", "BillingMode")
	l.Spec = r.get("configurationCH", "ConfigName", "ConfigurationCode")
	l.Item = r.get("chargeItemDesc", "chargeItem", "Element", "ChargeItemCode", "Factor")
	l.Quantity = r.get("amount", "Count", "UseDuration", "capacity")
	l.Price = r.get("unitPrice", "Price")
	l.Unit = r.get("amountUnit", "Unit", "UseDurationUnit", "pricingUnit")
	l.Start = r.get("startTime", "ExpenseBeginTime", "serviceStartTime", "AmortizedBeginTime")
	l.End = r.get("endTime", "ExpenseEndTime", "serviceEndTime", "AmortizedEndTime")
	tag := "Tag"
	if baidu {
		tag = "tag"
	}
	l.Tags = billTags(r[tag])
	due, paid, orig, disc, coupon := "PayableAmount", "RealValue", "OriginalBillAmount", "PreferentialBillAmount", "CouponAmount"
	if baidu {
		due, paid, orig, disc, coupon = "financePrice", "cash", "originPrice", "discountPrice", "couponPrice"
	}
	if share {
		due, paid, orig, disc, coupon = "DailyAmortizedPayableAmount", "", "DailyAmortizedOriginalBillAmount", "DailyAmortizedPreferentialBillAmount", "DailyAmortizedCouponAmount"
		if baidu {
			due, orig, disc, coupon = "shareFinancePrice", "shareCatalogPrice", "shareDiscountPrice", "shareCouponPrice"
		}
	}
	l.PaidMissing = !share && r.get(paid) == ""
	for dest, key := range map[*int64]string{&l.Due: due, &l.Paid: paid, &l.Original: orig, &l.Discount: disc, &l.Coupon: coupon} {
		if key == "" || r.get(key) == "" && key != due {
			continue
		}
		n, e := amount(r.get(key))
		if e != nil {
			return l, e
		}
		*dest = n
	}
	return l, nil
}

type cloudPage struct {
	TotalCount *int
	PageNo     int
	Bills      []billRow
	AccountID  string
	Result     struct {
		List    []billRow
		Total   *int
		Warning string
	}
	ResponseMetadata struct{ Error any }
}

func billRequest(k cloudKeys, month, op string, page int) *http.Request {
	if strings.HasPrefix(op, "List") {
		body := M{"BillPeriod": month, "Limit": 100, "Offset": (page - 1) * 100, "NeedRecordNum": 1}
		if op == "ListAmortizedCostBillDetail" {
			delete(body, "BillPeriod")
			body["AmortizedMonth"] = month
		}
		req, _ := http.NewRequest("POST", "https://open.volcengineapi.com/?Action="+op+"&Version=2022-01-01", strings.NewReader(encoded(body)))
		req.Header.Set("Content-Type", "application/json")
		cred := base.Credentials{Service: "billing", Region: "cn-beijing", AccessKeyID: k.Access, SecretAccessKey: k.Secret}
		return cred.Sign(req)
	}
	path := "/v1/bill/resource/month"
	method := "GET"
	q := url.Values{"pageNo": {strconv.Itoa(page)}, "pageSize": {"100"}, "month": {month}}
	var body []byte
	switch op {
	case "share":
		path = "/v1/bill/share/bill"
		q.Set("showTags", "true")
		q.Set("showDeductPrice", "true")
	case "items":
		path = "/v1/bill/resource/chargeitem"
		method = "POST"
		q = url.Values{}
		body = []byte(encoded(M{"billMonth": month, "pageNo": page, "pageSize": 100}))
	default:
		q.Set("productType", op)
	}
	req, _ := http.NewRequest(method, "https://billing.baidubce.com"+path, bytes.NewReader(body))
	req.URL.RawQuery = q.Encode()
	var raw bce.Request
	raw.SetMethod(method)
	raw.SetUri(path)
	raw.SetHeader("Host", req.URL.Host)
	if len(body) > 0 {
		raw.SetHeader("Content-Type", "application/json")
		raw.SetHeader("Content-Length", strconv.Itoa(len(body)))
	}
	for key, value := range q {
		raw.SetParam(key, value[0])
	}
	(&bceauth.BceV1Signer{}).Sign(&raw, &bceauth.BceCredentials{AccessKeyId: k.Access, SecretAccessKey: k.Secret}, &bceauth.SignOptions{HeadersToSign: bceauth.DEFAULT_HEADERS_TO_SIGN, ExpireSeconds: 1800})
	for key, value := range raw.Headers() {
		req.Header.Set(key, value)
	}
	return req
}

var billClient = &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func billPages(client *http.Client, k cloudKeys, j CostJob, op string) ([]CostLine, error) {
	var lines []CostLine
	expected := -1
	seen := map[string]bool{}
	for page := 1; page <= 10000; page++ {
		if page > 1 {
			time.Sleep(120 * time.Millisecond)
		}
		res, e := client.Do(billRequest(k, j.Period, op, page))
		if e != nil {
			return nil, errors.New("账单服务连接失败")
		}
		var p cloudPage
		dec := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
		dec.UseNumber()
		e = dec.Decode(&p)
		res.Body.Close()
		if res.StatusCode != 200 || e != nil || p.ResponseMetadata.Error != nil {
			return nil, fmt.Errorf("%s 请求失败 (HTTP %d)，请检查账单权限与账期", op, res.StatusCode)
		}
		rows, total := p.Bills, p.TotalCount
		baidu := !strings.HasPrefix(op, "List")
		if !baidu {
			rows, total = p.Result.List, p.Result.Total
			if p.Result.Warning != "" {
				return nil, errors.New("账单服务返回数据警告，需核对")
			}
		}
		if total == nil || *total < 0 || expected >= 0 && expected != *total || len(rows)+len(lines) > *total || p.PageNo != 0 && p.PageNo != page {
			return nil, errors.New("账单分页总数异常，请重试")
		}
		expected = *total
		hash := digest(encoded(rows))
		if seen[hash] {
			return nil, errors.New("账单分页重复")
		}
		seen[hash] = true
		for _, r := range rows {
			field := "BillPeriod"
			if j.Book == "share" {
				field = "AmortizedMonth"
			}
			if baidu {
				field = "billMonth"
			}
			if m := r.get(field); m != "" && m != j.Period {
				return nil, errors.New("账期不符，未入库")
			}
			l, e := normalizeBill(r, baidu, j.Book == "share")
			if e != nil {
				return nil, e
			}
			if baidu {
				l.Payer = p.AccountID
				if l.Owner == "" {
					l.Owner = p.AccountID
				}
				if l.Mode == "" && op != "items" {
					l.Mode = op
				}
			}
			lines = append(lines, l)
		}
		if len(lines) == expected {
			return lines, nil
		}
		if len(rows) == 0 {
			break
		}
	}
	return nil, errors.New("未能取得完整账单")
}
func cloudBills(s Scope, j CostJob, k cloudKeys) ([]CostLine, string, error) {
	get := func(op string) ([]CostLine, error) { return billPages(billClient, k, j, op) }
	if s.Provider == "volcengine" || j.Book == "share" {
		op := "share"
		if s.Provider == "volcengine" {
			op = "ListBillDetail"
			if j.Book == "share" {
				op = "ListAmortizedCostBillDetail"
			}
		}
		rows, e := get(op)
		return rows, "", e
	}
	pre, e := get("prepay")
	if e != nil {
		return nil, "", e
	}
	post, e := get("postpay")
	if e != nil {
		return nil, "", e
	}
	if len(post) == 0 {
		return pre, "", nil
	}
	items, e := get("items")
	note := ""
	if e != nil {
		note = "计费项采集失败，已保留资源月账单"
	} else {
		post, note = mergeCharges(post, items)
	}
	return append(pre, post...), note, nil
}

// Never add a charge-item bill on top of the same monthly resource bill.
func mergeCharges(post, items []CostLine) ([]CostLine, string) {
	type key struct{ bill, sku, id string }
	id := func(l CostLine) key { return key{l.Bill, l.SKU, l.Native} }
	groups := map[key][]CostLine{}
	counts := map[key]int{}
	for _, l := range items {
		groups[id(l)] = append(groups[id(l)], l)
	}
	for _, l := range post {
		counts[id(l)]++
	}
	var out []CostLine
	note := ""
	for _, l := range post {
		group := groups[id(l)]
		var sum int64
		for _, v := range group {
			sum += v.Due
		}
		if len(group) == 0 || l.Bill == "" || sum != l.Due || counts[id(l)] != 1 {
			out = append(out, l)
			note = "部分计费项无法逐笔核对，保留资源月账单"
			continue
		}
		var allocated int64
		for i, v := range group {
			v.PaidMissing = l.PaidMissing
			v.Tags = l.Tags
			v.Name = l.Name
			v.Owner = l.Owner
			v.Payer = l.Payer
			v.Mode = l.Mode
			v.Category = l.Category
			if i == len(group)-1 {
				v.Paid = l.Paid - allocated
			} else if sum != 0 {
				x := new(big.Int).Mul(big.NewInt(l.Paid), big.NewInt(v.Due))
				v.Paid = x.Quo(x, big.NewInt(sum)).Int64()
				allocated += v.Paid
			}
			if len(group) > 1 {
				v.Category += " · 现金按项分摊"
			}
			out = append(out, v)
		}
	}
	return out, note
}
