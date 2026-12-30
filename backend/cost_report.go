package main

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
)

type costDelta struct {
	Scope                                                uint
	SKU, Native, Region, Name, Item, Unit, Owner, Mode   string
	Before, Now                                          int64
	OldRows, NewRows                                     int
	OldSpec, NewSpec, OldPrice, NewPrice, OldQty, NewQty string
	OldDiscount, NewDiscount                             int64
	Reason                                               string
}

func (d costDelta) reason() string {
	switch {
	case d.OldRows == 0:
		return "本月出现计费"
	case d.NewRows == 0:
		return "本月未见计费"
	}
	var parts []string
	for _, p := range [][3]string{{d.OldSpec, d.NewSpec, "规格变化"}, {d.OldQty, d.NewQty, "用量变化"}, {d.OldPrice, d.NewPrice, "单价变化"}} {
		if p[0] != p[1] && p[0] != "" && p[1] != "" {
			parts = append(parts, p[2])
		}
	}
	if d.OldDiscount != d.NewDiscount {
		parts = append(parts, "优惠金额变化")
	}
	if len(parts) == 0 {
		return "待核对"
	}
	return strings.Join(parts, "、")
}
func costIDs(scopes []Scope) []uint {
	ids := []uint{}
	for _, s := range scopes {
		ids = append(ids, s.ID)
	}
	return ids
}
func costReport(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	u := who(c)
	view := c.DefaultQuery("view", "overview")
	metric := c.DefaultQuery("metric", "due")
	book, col := "bill", "due"
	switch metric {
	case "share":
		book = "share"
	case "paid":
		col = "paid"
	case "due":
	default:
		fail(c, 400)
		return
	}
	start, end, month := c.Query("from"), c.Query("to"), c.Query("month")
	t, e := time.Parse("2006-01", start)
	endTime, ee := time.Parse("2006-01", end)
	if _, err := time.Parse("2006-01", month); e != nil || ee != nil || err != nil || start < "2000-01" || start > month || month > end || end > costMonth(time.Now(), 0) || endTime.After(t.AddDate(0, 35, 0)) {
		fail(c, 400)
		return
	}
	prevTime, _ := time.Parse("2006-01", month)
	prev := costMonth(prevTime, -1)
	first := costMonth(t, -1)
	allowed := costAccounts(u, "cost.read")
	if len(allowed) == 0 {
		fail(c, 403)
		return
	}
	var ids []uint
	for _, s := range allowed {
		if v := c.Query("provider"); v != "" && s.Provider != v {
			continue
		}
		if v := c.Query("scope"); v != "" && v != txt(s.ID) {
			continue
		}
		ids = append(ids, s.ID)
	}
	if len(ids) == 0 {
		fail(c, 403)
		return
	}
	actions := []string{"cost.read"}
	switch view {
	case "export":
		actions = append(actions, "cost.detail", "cost.export")
	case "detail", "delta":
		actions = append(actions, "cost.detail")
	case "overview":
	default:
		fail(c, 400)
		return
	}
	if view != "overview" {
		scopes := costIDs(costAccounts(u, actions...))
		for _, id := range ids {
			if !containsID(scopes, id) {
				fail(c, 403)
				return
			}
		}
	}
	var tags map[string]string
	for _, v := range c.QueryArray("tag") {
		key, val, ok := strings.Cut(v, "=")
		if !ok || key == "" {
			fail(c, 400)
			return
		}
		if tags == nil {
			tags = map[string]string{}
		}
		tags[key] = val
	}
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 || page > 1000000 {
		page = 1
	}
	result := M{"accounts": allowed, "detail": costIDs(costAccounts(u, "cost.read", "cost.detail")), "export": costIDs(costAccounts(u, "cost.read", "cost.detail", "cost.export")), "sync": costIDs(costAccounts(u, "cost.read", "cost.sync"))}
	must(db.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ").Error; e != nil {
			return e
		}
		base := func(table string) *gorm.DB {
			return tx.Table(table).Where("scope in ? and book=? and period between ? and ?", ids, book, first, end)
		}
		filter := func(q *gorm.DB) *gorm.DB {
			for _, k := range []string{"product", "sku", "mode", "region", "spec", "owner"} {
				if v := c.Query(k); v != "" {
					q = q.Where(k+"=?", v)
				}
			}
			if tags != nil {
				q = q.Where("tags @> ?::jsonb", encoded(tags))
			}
			if c.Query("untagged") == "1" {
				q = q.Where("tags='{}'::jsonb")
			}
			if k := c.Query("missing"); k != "" {
				q = q.Where("not jsonb_exists(tags,?)", k)
			}
			return q
		}
		var jobs []CostJob
		if e := base("cost_jobs").Order("period desc,scope").Find(&jobs).Error; e != nil {
			return e
		}

		for i := range jobs {
			if metric == "paid" && jobs[i].PaidMissing && jobs[i].State == "ready" {
				jobs[i].State = "failed"
				jobs[i].Message = "部分账单缺少现金或实值字段，仅统计已提供的金额"
			}
		}
		result["jobs"] = jobs
		if view == "overview" {
			facets := map[string][]string{}
			for _, k := range []string{"product", "sku", "region", "mode", "spec", "owner"} {
				var values []string
				if e := base("cost_totals").Distinct(k).Where(k+"<>''").Order(k).Pluck(k, &values).Error; e != nil {
					return e
				}
				facets[k] = values
			}
			var pairs []struct{ Key, Value string }
			if e := base("cost_totals").Joins("cross join lateral jsonb_each_text(tags) kv").Select("distinct kv.key,kv.value").Order("kv.key,kv.value").Scan(&pairs).Error; e != nil {
				return e
			}
			result["tags"] = pairs
			result["facets"] = facets
			group := c.Query("group")
			part := "''"
			args := []any{}
			if group == "tag" && c.Query("key") != "" {
				part = "tags->>?"
				args = append(args, c.Query("key"))
			}
			var series []struct {
				Scope           uint
				Period, Product string
				Segment         *string
				Amount          int64
			}
			if e := filter(base("cost_totals")).Select("scope,period,product,"+part+" as segment,sum("+col+") as amount", args...).Group("scope,period,product,segment").Scan(&series).Error; e != nil {
				return e
			}
			result["series"] = series
		} else {
			q := filter(base("cost_lines"))
			if s := strings.TrimSpace(c.Query("q")); s != "" {
				q = q.Where("strpos(lower(concat_ws(' ',native,name,bill,item)),lower(?))>0", s)
			}
			if view == "delta" {
				q = q.Where("period in ?", []string{prev, month})
				cols := "scope,sku,native,region,item,unit,owner,mode"
				sel := cols + ",max(name) as name"
				for i, m := range []string{prev, month} {
					prefix := []string{"old_", "new_"}[i]
					cond := " filter(where period='" + m + "')"
					sel += ",coalesce(sum(" + col + ")" + cond + ",0) as " + []string{"before", "now"}[i] + ",count(*)" + cond + " as " + prefix + "rows"
					for _, k := range []string{"price", "spec"} {
						sel += ",string_agg(distinct " + k + ",' / ' order by " + k + ")" + cond + " as " + prefix + k
					}
					sel += ",sum(discount+coupon)" + cond + " as " + prefix + "discount, sum(case when quantity ~ '^-?[0-9]+([.][0-9]+)?$' then quantity::numeric end)" + cond + "::text as " + prefix + "qty"
				}
				sub := q.Select(sel).Group(cols)
				deltas := func() *gorm.DB { return tx.Table("(?) as changes", sub).Where("now<>before") }
				var sums struct {
					Count              int
					Increase, Decrease int64
				}
				if e := deltas().Select("count(*) as count,sum(greatest(now-before,0)) as increase,sum(least(now-before,0)) as decrease").Scan(&sums).Error; e != nil {
					return e
				}
				var rows []costDelta
				if e := deltas().Order("abs(now-before) desc,scope,sku,native,region,item,unit,owner,mode").Limit(25).Offset((page - 1) * 25).Scan(&rows).Error; e != nil {
					return e
				}
				var refs []string
				for i := range rows {
					rows[i].Reason = rows[i].reason()
					refs = append(refs, rows[i].Native)
				}
				result["changes"] = rows
				result["sums"] = sums
				result["links"] = costLinks(tx, u, ids, refs, prev, month)
			} else {
				q = q.Where("period=?", month)
				order := map[string]string{"asc": col + " asc,id", "name": "name,id", "time": "start desc,id"}[c.Query("sort")]
				if order == "" {
					order = col + " desc,id"
				}
				if view == "export" {
					var count int64
					if e := q.Session(&gorm.Session{}).Count(&count).Error; e != nil {
						return e
					}
					if count > 1048575 {
						fail(c, 413)
						return nil
					}
					if e := tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.export %v %s %s %d", ids, month, metric, count)}).Error; e != nil {
						return e
					}
					return costExcel(c, q.Order(order), allowed, month, col, book)
				}
				var sums struct {
					Count  int
					Amount int64
				}
				if e := q.Session(&gorm.Session{}).Select("count(*) as count,sum(" + col + ") as amount").Scan(&sums).Error; e != nil {
					return e
				}
				var rows []CostLine
				if e := q.Order(order).Limit(25).Offset((page - 1) * 25).Find(&rows).Error; e != nil {
					return e
				}
				var refs []string
				for _, r := range rows {
					refs = append(refs, r.Native)
				}
				result["lines"] = rows
				result["sums"] = sums
				result["links"] = costLinks(tx, u, ids, refs, prev, month)
			}
		}
		c.JSON(200, result)
		return nil
	}))
}
func containsID(ids []uint, id uint) bool {
	for _, n := range ids {
		if id == n {
			return true
		}
	}
	return false
}
func costLinks(tx *gorm.DB, u principal, ids []uint, refs []string, prev, month string) any {
	var links []struct {
		ID, Native, Account, Provider, Region, Kind, Product string
		Events                                               int
	}
	end, _ := time.ParseInLocation("2006-01", month, cn)
	begin, _ := time.ParseInLocation("2006-01", prev, cn)
	must(tx.Table("resources r").Joins("join scopes s on s.id=r.scope").Select("r.id,r.kind,r.product,r.native,s.provider,s.account,s.region,(select count(*) from changes c where c.resource=r.id and r.scope in ? and c.time>=? and c.time<?) events", u.scopes("asset.history.read"), begin, end.AddDate(0, 1, 0)).Where("(s.provider,s.account) in (select provider,account from scopes where id in ?) ", ids).Where("r.scope in ? and r.native<>'' and r.native in ?", u.scopes("asset.read"), refs).Scan(&links).Error)
	return links
}

// Inline strings avoid interpreting cloud-controlled cells as formulas.
func costExcel(c *gin.Context, q *gorm.DB, scopes []Scope, period, col, book string) error {
	rows, e := q.Rows()
	if e != nil {
		return e
	}
	defer rows.Close()
	accounts := map[uint]string{}
	for _, s := range scopes {
		accounts[s.ID] = s.Provider + "/" + s.Account
	}
	c.Header("Content-Disposition", "attachment; filename=cost-"+period+"-"+book+"-"+col+".xlsx")
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	z := zip.NewWriter(c.Writer)
	const ns = "http://schemas.openxmlformats.org/"
	const sheet = ns + "spreadsheetml/2006/main"
	const rel = ns + "officeDocument/2006/relationships"
	for name, body := range map[string]string{
		"[Content_Types].xml":        `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<workbook xmlns="` + sheet + `" xmlns:r="` + rel + `"><sheets><sheet name="费用明细" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	} {
		w, e := z.Create(name)
		if e != nil {
			return e
		}
		if _, e = fmt.Fprint(w, body); e != nil {
			return e
		}
	}
	w, e := z.Create("xl/worksheets/sheet1.xml")
	if e != nil {
		return e
	}
	fmt.Fprint(w, `<worksheet xmlns="`+sheet+`"><sheetData>`)
	row := func(values ...any) {
		fmt.Fprint(w, "<row>")
		for _, v := range values {
			if n, ok := v.(int64); ok {
				fmt.Fprintf(w, "<c><v>%.6f</v></c>", float64(n)/1e6)
			} else {
				fmt.Fprint(w, `<c t="inlineStr"><is><t>`)
				xml.EscapeText(w, []byte(fmt.Sprint(v)))
				fmt.Fprint(w, "</t></is></c>")
			}
		}
		fmt.Fprint(w, "</row>")
	}
	label := "应付"
	if book == "share" {
		label = "摊销"
	}
	row("账期", "云账号", "资源账号", "付款账号", "产品", "产品代码", "地域", "资源", "资源 ID", "账单", "规格", "计费方式", "类型", "计费项", "开始", "结束", "用量", "单位", "单价", "标签", "原价", "优惠", "券", label, "现金 / 实值")
	for rows.Next() {
		var l CostLine
		if e = q.ScanRows(rows, &l); e != nil {
			return e
		}
		var paid any = l.Paid
		if book == "share" || l.PaidMissing {
			paid = ""
		}
		row(l.Period, accounts[l.Scope], l.Owner, l.Payer, l.Product, l.SKU, l.Region, l.Name, l.Native, l.Bill, l.Spec, l.Mode, l.Category, l.Item, l.Start, l.End, l.Quantity, l.Unit, l.Price, encoded(l.Tags), l.Original, l.Discount, l.Coupon, l.Due, paid)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	fmt.Fprint(w, "</sheetData></worksheet>")
	return z.Close()
}
