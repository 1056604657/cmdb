package main

import (
	"errors"
	"github.com/1056604657/cmdb/backend/collector"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// Account-wide products share the existing DNS home scope. Serialize competing region registrations.
type DNSHome struct {
	Provider string `gorm:"primaryKey"`
	Account  string `gorm:"primaryKey"`
	Scope    uint
}

func home(tx *gorm.DB, scope uint) error {
	var s Scope
	if err := tx.First(&s, scope).Error; err != nil {
		return err
	}
	binding := DNSHome{s.Provider, s.Account, scope}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&binding).Error; err != nil {
		return err
	}
	var actual DNSHome
	if err := tx.Where("provider=? and account=?", s.Provider, s.Account).Take(&actual).Error; err != nil {
		return err
	}
	if actual.Scope != scope {
		return errors.New("账号级产品已在其他地域登记")
	}
	return nil
}

var probes = map[string][2]string{
	"BCC/compute.instance": {"bdetail", "instanceId"}, "ENI/net.eni": {"benid", "eniId"},
	"CDS/storage.disk": {"bvolume", "volumeId"}, "BLB/lb.instance": {"bapp", "blbId"},
	"SG/policy.group": {"bsgd", "securityGroupId"}, "RDS/data.database": {"brdsdetail", "instanceId"}, "SCS/data.cache": {"bredisdetail", "instanceId"},
	"RDS MySQL/data.database": {"vrdsdetail", "InstanceId"}, "RDS PostgreSQL/data.database": {"vpgdetail", "InstanceId"}, "Redis/data.cache": {"vredisdetail", "InstanceId"},
	"CLB/lb.instance": {"vclbattr", "LoadBalancerId"}, "CLB/lb.listener": {"vclistener", "ListenerId"}, "CLB/lb.group": {"vcsgp", "ServerGroupId"},
}

// Perform extra network IO before locking the publication. Plain HTTP 404,
// bad credentials and malformed responses never count as proof of deletion.
func verifyMissing(db *gorm.DB, s Scope, fetch collector.Fetch, items map[string]*collector.Asset, counts map[string]M, report collector.Report) (map[string]bool, error) {
	var rows []Resource
	if e := db.Select("id,key,kind,product,native,since").Where("scope=? and missing>=? and since is not null", s.ID, setting("MISSING_RUNS", 3, 2)-1).Find(&rows).Error; e != nil {
		return nil, e
	}
	held := map[string]bool{}
	for _, r := range rows {
		if report.Held(r.Product, r.Kind) || items[r.Key] != nil || time.Since(*r.Since) < time.Duration(setting("MISSING_MINUTES", 60, 0))*time.Minute {
			continue
		}
		probe := probes[r.Product+"/"+r.Kind]
		if r.Kind == "policy.group" && s.Provider == "volcengine" {
			probe = [2]string{"vsg", "SecurityGroupId"}
		}
		op := probe[0]
		if op == "" || collector.Ops[op].Provider != s.Provider {
			continue
		}
		if list := collector.InventoryOp(r.Product); list != "" && counts[list] == nil {
			continue
		}
		held[r.ID] = true
		c := counts[op]
		if c == nil {
			continue
		}
		start := time.Now()
		_, err := fetch(op, M{probe[1]: r.Native})
		calls, _ := c["calls"].(int)
		c["calls"] = calls + 1
		ms, _ := c["duration_ms"].(int64)
		c["duration_ms"] = ms + time.Since(start).Milliseconds()
		if errors.Is(err, collector.ErrResourceAbsent) {
			delete(held, r.ID)
		} else {
			c["status"] = "unconfirmed"
		}
	}
	return held, nil
}

// Older accounts may predate global inventory. Prefer the existing binding,
// otherwise consistently assign the first registered scope, even on concurrent starts.
func accountHome(db *gorm.DB, s Scope) (bool, error) {
	var binding DNSHome
	q := "provider=? AND account=?"
	if err := db.Where(q, s.Provider, s.Account).Find(&binding).Error; err != nil {
		return false, err
	}
	if binding.Scope == 0 {
		var first Scope
		if err := db.Where(q, s.Provider, s.Account).First(&first).Error; err != nil {
			return false, err
		}
		if err := home(db, first.ID); err != nil {
			return false, err
		}
		binding.Scope = first.ID
	}
	return binding.Scope == s.ID, nil
}
