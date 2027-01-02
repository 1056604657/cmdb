package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type patchTransport func(context.Context, FixHost, string) ([]FixChange, error)

func setFix(tx *gorm.DB, p *FixPlan, state, message string) error {
	p.State = state
	p.Message = message
	p.Permit = nil
	if e := tx.Save(p).Error; e != nil {
		return e
	}
	return auditFix(tx, *p, state)
}

func verification(tx *gorm.DB, p *FixPlan) error {
	var task AutoTask
	if e := tx.Omit("Output").Take(&task, p.Verification).Error; e != nil {
		return e
	}
	if task.State == "queued" || task.State == "running" {
		return nil
	}
	if task.State != "success" {
		return setFix(tx, p, "unknown", "升级返回成功，但复检未完成，请人工核实")
	}
	h := p.Hosts[p.Index]
	var inv SecurityInventory
	if e := tx.Where("resource_id=? AND generation=? AND task_id=?", h.Target.ResourceID, h.Target.Generation, task.ID).Take(&inv).Error; e != nil {
		return setFix(tx, p, "unknown", "复检清单已变化，请人工核实")
	}
	for _, x := range h.Changes {
		var versions []string
		if e := tx.Model(&InstalledPackage{}).Where("snapshot_id=? AND name=? AND arch=?", inv.SnapshotID, x.Name, x.Arch).Pluck("version", &versions).Error; e != nil {
			return e
		}
		if len(versions) != 1 {
			return setFix(tx, p, "unknown", "复检缺少唯一的软件包版本")
		}
		if order, err := versionOrder(h.Manager, versions[0], x.Candidate); err != nil || order != 0 {
			return setFix(tx, p, "unknown", "复检版本与批准目标不一致，已停止")
		}
	}
	if inv.Assessed == "" {
		if time.Since(task.UpdatedAt) > 15*time.Minute {
			return setFix(tx, p, "unknown", "公告重算超时，请人工复核")
		}
		return nil
	}
	if inv.Assessed != h.FeedRevision {
		return setFix(tx, p, "unknown", "公告版本已变更，请重新评估")
	}
	for _, x := range h.Changes {
		var n int64
		if e := tx.Model(&SecurityFinding{}).Where("resource_id=? AND task_id=? AND name=? AND arch=?", inv.ResourceID, task.ID, x.Name, x.Arch).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return setFix(tx, p, "unknown", "复检发现相关软件包仍有安全公告，请复核")
		}
	}
	p.Index++
	if p.Index == len(p.Hosts) {
		return setFix(tx, p, "verified", "批准版本已安装，复检未命中相关公告。请核对服务状态及重启需求")
	}
	if p.Stop {
		return setFix(tx, p, "stopped", "当前主机已复检，已停止后续主机")
	}
	return setFix(tx, p, "approved", "上一台已复检，等候下一台")
}

func verificationTask(tx *gorm.DB, p *FixPlan) error {
	h := p.Hosts[p.Index]
	batch := uuid.NewString()
	t := AutoTask{Operation: securityInspect, UID: p.UID, Batch: batch, Request: batch, Target: h.Target, Revision: p.Revision, Commit: p.Commit, Forks: 1, Disk: 85, Memory: 90, State: "queued", Message: "升级后只读复检"}
	if e := tx.Create(&AutoBatch{Batch: batch, UID: p.UID}).Error; e != nil {
		return e
	}
	if e := tx.Create(&t).Error; e != nil {
		return e
	}
	p.Verification = t.ID
	return setFix(tx, p, "verifying", "安装程序返回成功，等待独立采包及公告重算")
}

// Called only by the automation worker's single executor loop. No SSH calls under database locks.
func fixStep(send patchTransport) (bool, error) {
	var p FixPlan
	var permit []byte
	var work string
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('cmdb/ansible/claim'))").Error; e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&AutoTask{}).Where("state='running'").Count(&n).Error; e != nil || n != 0 {
			return e
		}
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state IN ('checking','approved','requested','signed','running','preparing','verifying') OR (state='ready' AND expires<now())").Order("created_at,id").Take(&p).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		switch p.State {
		case "verifying":
			return verification(tx, &p)
		case "running":
			return setFix(tx, &p, "unknown", "执行器中断，禁止自动重试，请先人工核实")
		case "preparing":
			return setFix(tx, &p, "blocked", "预检中断，请重新发起")
		case "requested":
			if time.Since(p.UpdatedAt) > 75*time.Second {
				return setFix(tx, &p, "blocked", "签发超时或权限已变更")
			}
			return nil
		case "ready":
			return setFix(tx, &p, "expired", "已超时，请重新预检")
		}
		if !fixValid(tx, p, p.State != "checking", p.State != "checking") {
			return setFix(tx, &p, "blocked", "权限、清单、资产、公告、版本或时限已变化，请重新预检")
		}
		switch p.State {
		case "checking":
			work = "preparing"
			return setFix(tx, &p, work, "正在只读核对已安装版本、仓库和依赖")
		case "approved":
			return setFix(tx, &p, "requested", "正在复核执行权限")
		case "signed":
			var e error
			permit, e = openAuto(p.Permit, "security/"+p.ID)
			if e != nil || time.Since(p.UpdatedAt) > 55*time.Second {
				return setFix(tx, &p, "blocked", "单次授权不可用或过期")
			}
			work = "running"
			return setFix(tx, &p, work, "已领取单机授权，正在核对最终事务")
		}
		return nil
	})
	if err != nil || work == "" {
		return false, err
	}
	var failure string
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	if work == "preparing" {
		for i, h := range p.Hosts {
			var live FixPlan
			if db.Select("state").Where("id=?", p.ID).Take(&live).Error != nil || live.State != work {
				return true, nil
			}
			changes, e := send(ctx, h, encoded(M{"Check": payload(p, h, 0)}))
			if e != nil {
				failure = fmt.Sprintf("%s · %s", h.Target.Name, e)
				break
			}
			p.Hosts[i].Changes = changes
		}
	} else {
		h := p.Hosts[p.Index]
		changes, e := send(ctx, h, string(permit))
		if e != nil {
			failure = e.Error()
		} else if encoded(changes) != encoded(h.Changes) {
			failure = "安装程序返回的包事务不符"
		}
	}
	return true, db.Transaction(func(tx *gorm.DB) error {
		var live FixPlan
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", p.ID).Take(&live).Error; e != nil {
			return e
		}
		if live.State != work {
			return nil
		}
		if work == "preparing" {
			if failure != "" {
				return setFix(tx, &live, "blocked", failure)
			}
			live.Hosts = p.Hosts
			live.Expires = time.Now().Add(15 * time.Minute)
			live.Hash = fixDigest(live)
			return setFix(tx, &live, "ready", "预检已完成，等待运维最终确认")
		}
		if failure != "" {
			return setFix(tx, &live, "unknown", failure+"，后续主机已停止，请人工核实")
		}
		return verificationTask(tx, &live)
	})
}
