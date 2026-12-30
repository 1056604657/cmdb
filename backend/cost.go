package main

import (
	"crypto/cipher"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log"
	"strconv"
	"time"
)

// One billing scope per configured account, regardless of regional inventory.
type CostJob struct {
	Scope          uint   `gorm:"primaryKey;autoIncrement:false"`
	Period         string `gorm:"primaryKey"`
	Book           string `gorm:"primaryKey"`
	State, Message string
	Due            time.Time `gorm:"index"`
	Completed      *time.Time
	Lines          int
	PaidMissing    bool
}
type CostKey struct {
	Scope                                   uint
	Period, Book                            string
	Product, SKU, Region, Mode, Spec, Owner string
	Tags                                    map[string]string `gorm:"serializer:json;type:jsonb"`
}

// All persisted money is in millionths of CNY. Round only at display time.
type CostAmount struct{ Due, Paid int64 }
type CostTotal struct {
	CostKey
	CostAmount
}
type CostLine struct {
	ID uint `gorm:"primaryKey"`
	CostKey
	CostAmount
	Bill, Payer, Native, Name, Item, Quantity, Unit, Price, Start, End, Category string
	PaidMissing                                                                  bool
	Original, Discount, Coupon                                                   int64
}

var cn = time.FixedZone("CST", 8*3600)

func costMonth(t time.Time, delta int) string {
	t = t.In(cn)
	return time.Date(t.Year(), t.Month()+time.Month(delta), 1, 0, 0, 0, 0, cn).Format("2006-01")
}
func costAccounts(u principal, actions ...string) []Scope {
	q := db.Model(&Scope{}).Select("min(id)").Group("provider,account")
	for _, action := range actions {
		ids := u.scopes(action)
		if len(ids) == 0 {
			return nil
		}
		q = q.Having("bool_and(id in ?)", ids)
	}
	var scopes []Scope
	must(db.Where("id in (?)", q).Order("id").Find(&scopes).Error)
	return scopes
}
func costSync(c *gin.Context) {
	var in struct {
		Scope  uint
		Period string
	}
	if c.ShouldBindJSON(&in) != nil || in.Period < "2000-01" || in.Period > costMonth(time.Now(), 0) {
		fail(c, 400)
		return
	}
	if _, err := time.Parse("2006-01", in.Period); err != nil {
		fail(c, 400)
		return
	}
	u := who(c)
	for _, s := range costAccounts(u, "cost.read", "cost.sync") {
		if s.ID != in.Scope {
			continue
		}
		if !s.Demo {
			var count int64
			must(db.Model(&CloudCredential{}).Where("provider=? and account=?", s.Provider, s.Account).Count(&count).Error)
			if count != 1 {
				fail(c, 409)
				return
			}
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Exec("SET LOCAL lock_timeout='1s'").Error; e != nil {
				return e
			}
			for _, book := range []string{"bill", "share"} {
				j := CostJob{Scope: s.ID, Period: in.Period, Book: book, State: "queued", Due: time.Now().Add(-time.Hour)}
				if e := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}, {Name: "period"}, {Name: "book"}}, DoUpdates: clause.AssignmentColumns([]string{"due", "state"})}).Create(&j).Error; e != nil {
					return e
				}
			}
			return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.sync %d %s", s.ID, in.Period)}).Error
		})
		if err != nil {
			fail(c, 409)
			return
		}
		c.Status(204)
		return
	}
	fail(c, 403)
}
func costWorker(a cipher.AEAD, demo bool) {
	var next time.Time
	for {
		now := time.Now()
		if now.After(next) {
			if e := scheduleCosts(db, now, demo); e != nil {
				log.Print("cost scheduler unavailable")
			} else {
				next = now.Add(time.Minute)
			}
		}
		ok, e := costPass(db, a, demo)
		if e != nil {
			log.Print("cost queue unavailable")
		}
		if !ok || e != nil {
			time.Sleep(5 * time.Second)
		}
	}
}
func scheduleCosts(d *gorm.DB, now time.Time, demo bool) error {
	var ids []uint
	q := d.Model(&Scope{}).Select("min(id)").Where("demo=?", demo).Group("provider,account")
	if !demo {
		q = q.Where("exists (select 1 from cloud_credentials k where k.account=scopes.account and k.provider=scopes.provider)")
	}
	if e := q.Scan(&ids).Error; e != nil {
		return e
	}
	var jobs []CostJob
	for _, id := range ids {
		for i := 0; i <= 13; i++ {
			for _, book := range []string{"bill", "share"} {
				jobs = append(jobs, CostJob{Scope: id, Period: costMonth(now, -i), Book: book, State: "queued", Due: now})
			}
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	return d.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(jobs, 200).Error
}

// SKIP LOCKED gives each worker one account/month/book. A crash releases
// the lock and rolls back any partial replacement, leaving the job due.
func costPass(d *gorm.DB, a cipher.AEAD, demo bool) (bool, error) {
	found := false
	err := d.Transaction(func(tx *gorm.DB) error {
		var j CostJob
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("due<=now() and scope in (select id from scopes where demo=?)", demo).Order("due,period desc,book,scope").Take(&j).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		found = true
		var s Scope
		if e = tx.First(&s, j.Scope).Error; e != nil {
			return e
		}
		lines, note, e := readCosts(tx, a, s, j)
		now := time.Now().In(cn)
		j.Due = time.Date(now.Year(), now.Month(), now.Day()+1, 2, 0, 0, 0, cn)
		if e == nil && j.Lines > 0 && len(lines) == 0 {
			e = errors.New("原账单非空，本次返回零条，保留上次结果")
		}
		if e == nil {
			e = tx.Transaction(func(inner *gorm.DB) error { return replaceCosts(inner, j, lines) })
			if e != nil {
				e = errors.New("账单写入失败，保留上次结果")
			}
		}
		if e != nil {
			j.State = "failed"
			j.Message = e.Error()
		} else {
			j.PaidMissing = false
			for _, l := range lines {
				if l.PaidMissing {
					j.PaidMissing = true
					break
				}
			}
			j.State = "ready"
			j.Completed = &now
			j.Message = note
			j.Lines = len(lines)
			if j.Period < costMonth(now, -1) {
				j.Due = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
			}
		}
		return tx.Save(&j).Error
	})
	return found, err
}

const costWhere = "scope=? and period=? and book=?"

func replaceCosts(tx *gorm.DB, j CostJob, lines []CostLine) error {
	for _, v := range []any{&CostLine{}, &CostTotal{}} {
		if e := tx.Where(costWhere, j.Scope, j.Period, j.Book).Delete(v).Error; e != nil {
			return e
		}
	}
	for i := range lines {
		l := &lines[i]
		l.Scope = j.Scope
		l.Period = j.Period
		l.Book = j.Book
		if l.Tags == nil {
			l.Tags = map[string]string{}
		}
	}
	if len(lines) == 0 {
		return nil
	}
	if e := tx.CreateInBatches(lines, 500).Error; e != nil {
		return e
	}
	const dims = "scope,period,book,product,sku,region,mode,spec,owner,tags"
	return tx.Exec("insert into cost_totals ("+dims+",due,paid) select "+dims+",sum(due),sum(paid) from cost_lines where "+costWhere+" group by "+dims, j.Scope, j.Period, j.Book).Error
}
func readCosts(tx *gorm.DB, a cipher.AEAD, s Scope, j CostJob) ([]CostLine, string, error) {
	if s.Demo {
		return demoCosts(s, j), "模拟账单", nil
	}
	var v CloudCredential
	if a == nil || tx.Where("provider=? and account=?", s.Provider, s.Account).Take(&v).Error != nil {
		return nil, "", errors.New("未配置托管凭据")
	}
	k, e := v.unlock(a)
	if e != nil || checkAccount(tx, s, digest(k.Access)) != nil {
		return nil, "", errors.New("账号凭据或绑定无效")
	}
	return cloudBills(s, j, k)
}
func demoCosts(s Scope, j CostJob) []CostLine {
	var lines []CostLine
	n, _ := strconv.Atoi(j.Period[5:])
	for i, p := range []string{"BCC", "BCC", "BCC", "RDS", "BOS", "EIP", "BLB", "CDS"} {
		if i == 2 && n%3 == 1 {
			continue
		}
		if s.Provider == "volcengine" {
			p = map[string]string{"BCC": "ECS", "RDS": "RDS", "BOS": "TOS", "EIP": "EIP", "BLB": "CLB", "CDS": "EBS"}[p]
		}
		q := 100 + i*7 + n*9 + int(s.ID)*5
		if i == 3 {
			q = 720
		}
		rate := int64(24000000 / (i + 1))
		due := int64(q) * rate
		mode := "按量"
		if i == 3 {
			mode = "包年"
			if j.Book == "share" {
				due /= 12
			} else if n != 1 {
				continue
			}
		}
		tags := map[string]string{"env": []string{"prod", "test"}[i%2], "service": []string{"api", "order", "bi"}[i%3]}
		if i == 7 {
			tags = nil
		}
		id := fmt.Sprintf("i-demo-%02d", i+1)
		if i >= 3 {
			id = p + "-demo"
		}
		l := CostLine{CostKey: CostKey{Product: productGroup(p), SKU: p, Mode: mode, Region: s.Region, Tags: tags, Owner: s.Account, Spec: p + ".standard"}, CostAmount: CostAmount{Due: due, Paid: due}, Bill: fmt.Sprintf("%d-%s-%d", s.ID, j.Period, i), Native: id, Name: p + "-" + strconv.Itoa(i+1), Item: "用量", Quantity: strconv.Itoa(q), Price: fmt.Sprint(float64(rate) / 1e6), Unit: "小时", Original: due + 10000000, Discount: 10000000, Payer: s.Account}
		if i == 4 || i == 5 {
			l.Unit = "GB"
		}
		lines = append(lines, l)
	}
	return lines
}
