package collector

import (
	"errors"
	"strings"
)

type Result struct {
	Label  string `json:"label"`
	Status string `json:"status"`
	Count  int    `json:"count"`
	API    string `json:"api,omitempty"`
	Reason string `json:"reason,omitempty"`
}
type Report map[string]Result

// Only static operation identifiers, aggregates and sanitized results cross this boundary.
type Observer interface {
	Request(product, source string, page int)
	Page(records int)
	Product(key string, result Result)
}

func Group(product, kind string) string {
	if op := InventoryOp(product); op != "" {
		return Ops[op].Product
	}
	switch kind {
	case "image.machine", "spec.instance", "storage.snapshot", "net.subnet", "net.route", "net.route_table":
		if kind == "net.route" {
			return "net.route_table"
		}
		return kind
	}
	return product
}
func (m Report) Held(product, kind string) bool {
	v, ok := m[Group(product, kind)]
	return ok && v.Status != "ok"
}

// A group owns only newly added rows. Cross-group links are resolved after
// successful groups are merged. Never publish half of a paginated product.
func (r *reader) group(key, label string, collect func()) {
	if r.report == nil {
		collect()
		return
	}
	if key != "" && key[0] >= 'A' && key[0] <= 'Z' && !strings.Contains(label, key) {
		label += " · " + key
	}
	result := Result{Label: label, Status: "ok"}
	r.product = label
	r.source = ""
	r.added = nil
	defer func() {
		if x := recover(); x != nil {
			reason, ok := x.(invalid)
			if !ok {
				panic(x)
			}
			result.Status = "failed"
			result.Reason = string(reason)
			if c := r.counts[r.source]; c != nil {
				result.API = Ops[r.source].Operation
				if result.API == "" {
					result.API = Ops[r.source].Label
				}
				markFailed(c, reason)
			}
			for _, id := range r.added {
				delete(r.items, id)
			}
		} else {
			result.Count = len(r.added)
			// Interface discovery enriches existing hosts instead of adding rows.
			if key == "bcc_interfaces" {
				result.Count = len(r.ofKind(vm))
			}
		}
		r.report[key] = result
		if r.observer != nil {
			r.observer.Product(key, result)
		}
		r.added = nil
	}()
	collect()
}
func markFailed(c M, reason invalid) {
	c["status"] = "failed"
	if c["pages"].(int) > 0 {
		c["status"] = "partial"
	}
	switch reason {
	case "接口限流，重试已耗尽":
		c["status"] = "throttled"
	case "认证或授权失败":
		c["status"] = "denied"
	}
}
func (r *reader) require(key string) {
	if r.report != nil && r.report[key].Status != "ok" {
		panic(invalid("依赖采集失败，未执行 · " + r.report[key].Label))
	}
}

var labels = map[string]string{
	"files": "文件存储", "efs": "弹性文件存储 EFS", "functions": "函数计算 CFC", "logs": "日志服务", "rabbit": "RabbitMQ",
	"scaling": "弹性伸缩", "mongo": "MongoDB 数据库",
	"dns":          "DNS 解析",
	"vpn":          "VPN 网关",
	"redis":        "Redis 缓存",
	"postgres":     "RDS PostgreSQL",
	"rds":          "RDS 数据库",
	"object":       "对象存储",
	"cdn":          "CDN 加速",
	"waf":          "Web 应用防火墙 WAF",
	"cert":         "TLS 证书",
	"firewall":     "云防火墙",
	"interconnect": "跨网互联",
	"dedicated":    "专线",
	"kafka":        "消息队列 Kafka",
}

func CollectAll(provider, region string, fetch Fetch, home bool) (map[string]*Asset, map[string]M, Report, error) {
	return CollectObserved(provider, region, fetch, home, nil)
}

func CollectObserved(provider, region string, fetch Fetch, home bool, observer Observer) (map[string]*Asset, map[string]M, Report, error) {
	if provider != "baidu" && provider != "volcengine" {
		return nil, nil, nil, errors.New("未知云平台")
	}
	r := reader{observer: observer, product: "地域目录", provider: provider, region: region, fetch: fetch, counts: map[string]M{}, items: map[string]*Asset{}, report: Report{}}
	r.discoverRegions()
	if c := r.counts[r.source]; c["status"] != "ok" {
		r.report["regions"] = Result{Label: "地域目录", Status: "failed", API: Ops[r.source].Operation, Reason: "地域查询失败，请检查权限或网络"}
	}
	if observer != nil && r.report["regions"].Status == "failed" {
		observer.Product("regions", r.report["regions"])
	}
	r.inventory()
	for _, k := range strings.Split(AllProducts, ",") {
		label := labels[k]
		if k == "object" {
			if provider == "baidu" {
				label += " · BOS"
			} else {
				label += " · TOS"
			}
		}
		if provider == "baidu" && k == "redis" {
			label += " · SCS"
		}
		if provider == "volcengine" && k == "rds" {
			label += " · MySQL"
		}
		if !Supported(provider, k) {
			continue
		}
		if !home && Global(provider, k) {
			r.report[k] = Result{Label: label, Status: "home"}
			if observer != nil {
				observer.Product(k, r.report[k])
			}
			continue
		}
		r.group(k, label, func() {
			if k == "vpn" && provider == "baidu" {
				r.require("VPC")
			}
			on := map[string]bool{k: true}
			r.managed(on)
			r.extended(on)
		})
	}
	r.settingsFor(nil)
	for _, v := range r.report {
		if v.Status == "ok" {
			r.resolveExtended()
			reconcile(r.items)
			return r.items, r.counts, r.report, nil
		}
	}
	return nil, r.counts, r.report, errors.New("所有产品均未采集成功")
}
func (r *reader) ofKind(kinds ...string) []*Asset {
	var rows []*Asset
	for _, a := range r.items {
		for _, k := range kinds {
			if a.Kind == k {
				rows = append(rows, a)
				break
			}
		}
	}
	return rows
}
