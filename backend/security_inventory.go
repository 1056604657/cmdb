package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const securityInspect = "security_inspect"

func scanScopes(u principal, daily, baseline bool) []uint {
	ids := securityScopes(u, daily)
	if baseline {
		ids = slices.DeleteFunc(ids, func(id uint) bool { return !slices.Contains(u.Perm[id], "security.baseline.read") })
	}
	return ids
}
func securityScopes(u principal, daily bool) []uint {
	required := []string{"asset.read", "security.read", "security.inspect.run", "automation.playbook.run"}
	if daily {
		required = append(required, "automation.schedule")
	}
	return allowedScopes(u, required...)
}

type SecurityInventory struct {
	Feed, Assessed                                       string
	EvaluatedAt                                          *time.Time
	KernelPackage, KernelVersion, KernelArch             string
	ResourceID                                           string `gorm:"primaryKey"`
	Generation, Scope, TaskID, SnapshotID                uint
	ReceivedAt, ObservedAt                               time.Time
	Digest, OS, Version, Codename, Kernel, Arch, Manager string
	Total                                                int
}
type InstalledPackage struct {
	Module        string `json:"module,omitempty"`
	SnapshotID    uint   `json:"-" gorm:"index:pkg_lookup,priority:1"`
	Name          string `json:"name" gorm:"index:pkg_lookup,priority:2"`
	Version       string `json:"version"`
	Arch          string `json:"arch"`
	SourceName    string `json:"source_name,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
	Epoch         string `json:"epoch,omitempty"`
	Release       string `json:"release,omitempty"`
	SourceRPM     string `json:"source_rpm,omitempty"`
}
type inventoryReport struct {
	Baseline    map[string]string
	KernelOwner *InstalledPackage `json:"kernel_owner"`
	Schema      string
	Observed    time.Time `json:"observed_at"`
	Summary     struct {
		OS                             string `json:"os_id"`
		Version                        string `json:"os_version"`
		Codename, Kernel, Architecture string
		Status                         string `json:"package_status"`
		Manager                        string `json:"package_manager"`
		Count                          int    `json:"package_count"`
	}
	Packages []InstalledPackage
}
type inventoryChunk struct {
	Offset, Size int
	Digest       string
	Data         []byte
}
type inventoryStream struct {
	host, hash string
	size       int
	raw        []byte
}

func (s *inventoryStream) add(host string, c inventoryChunk) bool {
	if c.Size <= 0 || c.Size > 16<<20 || len(c.Data) == 0 || len(c.Data) > 96<<10 || len(c.Digest) != 64 {
		return false
	}
	if s.host == "" {
		s.host = host
		s.hash = c.Digest
		s.size = c.Size
	}
	if host == "" || s.host != host || s.hash != c.Digest || s.size != c.Size || len(s.raw) != c.Offset || len(s.raw)+len(c.Data) > c.Size {
		return false
	}
	s.raw = append(s.raw, c.Data...)
	return true
}

var packageField = regexp.MustCompile(`^[a-zA-Z0-9_+.~:()^%/@-]{1,512}$`)

func (s inventoryStream) report(host string) *inventoryReport {
	var r inventoryReport
	if host != s.host || len(s.raw) != s.size || digest(string(s.raw)) != s.hash || !utf8.Valid(s.raw) || json.Unmarshal(s.raw, &r) != nil {
		return nil
	}
	m := r.Summary
	if r.Schema != "cmdb.linux-inspection.v2" || r.Observed.IsZero() || m.Status != "ok" || m.Count != len(r.Packages) || m.Count < 1 || m.Count > 50000 || (m.Manager != "dpkg" && m.Manager != "rpm") {
		return nil
	}
	for _, v := range []string{m.OS, m.Version, m.Architecture, m.Kernel, m.Codename} {
		if len(v) > 256 || strings.ContainsAny(v, "\x00\r\n") {
			return nil
		}
	}
	if m.OS == "" || m.Version == "" || m.Architecture == "" || m.Kernel == "" {
		return nil
	}
	seen := map[[3]string]bool{}
	for _, p := range r.Packages {
		key := [3]string{p.Name, p.Arch, p.Version}
		if seen[key] {
			return nil
		}
		seen[key] = true
		for _, v := range []string{p.Name, p.Version, p.Arch, p.SourceName, p.SourceVersion, p.SourceRPM, p.Release, p.Epoch, p.Module} {
			if v != "" && !packageField.MatchString(v) {
				return nil
			}
		}
		if p.Name == "" || p.Arch == "" || p.Version == "" {
			return nil
		}
		if m.Manager == "dpkg" && (p.SourceName == "" || p.SourceVersion == "") {
			return nil
		}
		if m.Manager == "rpm" {
			if p.Release == "" || !strings.HasSuffix(p.Version, "-"+p.Release) {
				return nil
			}
			if p.Epoch != "(none)" {
				if _, e := strconv.ParseUint(p.Epoch, 10, 64); e != nil || !strings.HasPrefix(p.Version, p.Epoch+":") {
					return nil
				}
			}
		}
	}
	if k := r.KernelOwner; k != nil && !seen[[3]string{k.Name, k.Arch, k.Version}] {
		return nil
	}
	return &r
}

// The running task and the new inventory are committed together.
func publishInventory(tx *gorm.DB, t AutoTask, r *inventoryReport) error {
	h := t.Target
	var asset Resource
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND scope=? AND generation=? AND kind='compute.instance'", h.ResourceID, h.Scope, h.Generation).Take(&asset).Error; e != nil {
		return e
	}
	current := targetFromResource(asset, map[string]string{h.Alias: h.Fingerprint})
	if current.Blocked != "" || current.IP != h.IP || current.Native != h.Native || current.VPC != h.VPC {
		return errors.New("stale asset")
	}
	var prev SecurityInventory
	if e := tx.Where("resource_id=?", asset.ID).Find(&prev).Error; e != nil {
		return e
	}
	if prev.TaskID >= t.ID {
		return errors.New("late report")
	}
	slices.SortFunc(r.Packages, func(a, b InstalledPackage) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Arch, b.Arch), strings.Compare(a.Version, b.Version))
	})
	data, e := json.Marshal(r.Packages)
	if e != nil {
		return e
	}
	m := r.Summary
	inv := SecurityInventory{ResourceID: asset.ID, Scope: h.Scope, Generation: h.Generation, TaskID: t.ID, SnapshotID: prev.SnapshotID, ReceivedAt: time.Now(), ObservedAt: r.Observed, Digest: digest(string(data)), OS: m.OS, Version: m.Version, Codename: m.Codename, Kernel: m.Kernel, Arch: m.Architecture, Manager: m.Manager, Total: m.Count}
	if k := r.KernelOwner; k != nil {
		inv.KernelPackage = k.Name
		inv.KernelVersion = k.Version
		inv.KernelArch = k.Arch
	}
	if inv.Digest != prev.Digest || prev.Generation != h.Generation || prev.Scope != h.Scope {
		inv.SnapshotID = t.ID
		for i := range r.Packages {
			r.Packages[i].SnapshotID = t.ID
		}
		if e := tx.CreateInBatches(&r.Packages, 500).Error; e != nil {
			return e
		}
		if prev.SnapshotID != 0 {
			if e := tx.Where("snapshot_id=?", prev.SnapshotID).Delete(&InstalledPackage{}).Error; e != nil {
				return e
			}
		}
	}
	inv.Feed = feedKey(inv)
	if t.Baseline && len(r.Baseline) > 0 {
		if err := saveBaseline(tx, inv, r.Baseline); err != nil {
			return err
		}
	}
	return tx.Save(&inv).Error
}

func securityQuery(c *gin.Context, packages bool) *gorm.DB {
	u := who(c)
	ids := u.scopes("security.read")
	ids = slices.DeleteFunc(ids, func(id uint) bool {
		return !slices.Contains(u.Perm[id], "asset.read") || packages && !slices.Contains(u.Perm[id], "security.packages.read")
	})
	if len(ids) == 0 {
		fail(c, 403)
		return nil
	}
	return db.Table("resources r").Where("r.scope IN ? AND r.kind='compute.instance' AND r.scope IN (SELECT id FROM scopes WHERE NOT demo)", ids).Joins("LEFT JOIN security_inventories i ON i.resource_id=r.id AND i.scope=r.scope AND i.generation=r.generation")
}
func securityPage(c *gin.Context, q *gorm.DB, order string, out any) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 || page > 1000000 {
		fail(c, 400)
		return
	}
	var total int64
	must(q.Session(&gorm.Session{}).Select("*").Count(&total).Error)
	must(q.Order(order).Offset((page - 1) * 25).Limit(25).Scan(out).Error)
	c.JSON(200, M{"items": out, "total": total})
}
func securityHosts(c *gin.Context) {
	q := securityQuery(c, false)
	if q == nil {
		return
	}
	if scope := c.Query("scope"); scope != "" {
		id, e := strconv.ParseUint(scope, 10, 64)
		if e != nil {
			fail(c, 400)
			return
		}
		q = q.Where("r.scope=?", id)
	}
	if term := strings.TrimSpace(c.Query("q")); term != "" {
		q = q.Where("concat_ws(' ',r.name,r.native,r.fields->>'private_ip') ILIKE ?", "%"+term+"%")
	}
	var rows []struct {
		ID, Name, Native, OS, Version, Kernel, Arch, Manager, State, IP, Reason string
		Scope, Generation                                                       uint
		Total                                                                   int
		ReceivedAt, UpdatedAt                                                   *time.Time
	}
	q = q.Joins("LEFT JOIN LATERAL (SELECT state,updated_at,message FROM auto_tasks WHERE resource_id=r.id AND scope=r.scope AND generation=r.generation AND operation='security_inspect' ORDER BY id DESC LIMIT 1) a ON true").Select(`r.id,r.name,r.native,r.scope,r.generation,i.os,i.version,i.kernel,i.arch,i.manager,i.total,i.received_at,a.state,a.updated_at,
 CASE WHEN r.sources->'private_ip'->>'retained'='true' THEN ''
 WHEN jsonb_typeof(r.fields->'private_ip')='string' THEN r.fields->>'private_ip'
 WHEN jsonb_typeof(r.fields->'private_ip')='array' AND (r.fields->'private_ip'->>1) IS NULL THEN r.fields->'private_ip'->>0 END AS ip,
 CASE WHEN a.state='skipped' THEN a.message
 WHEN r.paused OR r.missing<>0 OR r.hold<>'' THEN '资产待核实'
 WHEN lower(r.fields->>'state') IS DISTINCT FROM 'running' THEN '未确认运行中'
 WHEN r.fields->>'os_name' ILIKE '%windows%' THEN '仅支持 Linux'
 ELSE '' END AS reason`)
	securityPage(c, q, "r.name,r.id", &rows)
}
func securityPackages(c *gin.Context) {
	q := securityQuery(c, true)
	if q == nil {
		return
	}
	q = q.Where("r.id=?", c.Param("id"))
	if raw := c.Query("generation"); raw != "" {
		generation, e := strconv.ParseUint(raw, 10, 63)
		if e != nil {
			fail(c, 400)
			return
		}
		q = q.Where("r.generation=?", generation)
		var n int64
		must(q.Session(&gorm.Session{}).Count(&n).Error)
		if n == 0 {
			fail(c, 404)
			return
		}
	}
	q = q.Joins("JOIN installed_packages p ON p.snapshot_id=i.snapshot_id")
	if term := strings.TrimSpace(c.Query("q")); term != "" {
		q = q.Where("p.name ILIKE ?", "%"+term+"%")
	}
	var rows []struct {
		InstalledPackage `gorm:"embedded"`
		KernelImage      bool `json:"kernel_image"`
	}
	securityPage(c, q.Select("p.*, (p.name=i.kernel_package AND p.version=i.kernel_version AND p.arch=i.kernel_arch) AS kernel_image"), "p.name,p.arch,p.version", &rows)
}
