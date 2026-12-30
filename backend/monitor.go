package main

import (
	"crypto/cipher"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/baidubce/bce-sdk-go/services/bcm"
	"github.com/baidubce/bce-sdk-go/services/bcm/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/volcengine/volc-sdk-golang/base"
	"gorm.io/gorm"
)

type MonitorPlan struct {
	Scope    uint `gorm:"primaryKey;autoIncrement:false"`
	Enabled  bool
	Extended bool
	UserID   string
}
type Stats struct {
	Count              int
	Average, P95, Peak float64
}
type Series map[string]map[int64]float64
type MonitorSample struct {
	Running  bool      `gorm:"-"`
	Resource string    `gorm:"primaryKey"`
	Scope    uint      `gorm:"index"`
	Next     time.Time `gorm:"index"`
	Checked  *time.Time
	Lease    string `json:"-"`
	Message  string
	Stats    map[string]Stats `gorm:"serializer:json;type:jsonb"`
	Data     Series           `gorm:"serializer:json;type:jsonb" json:",omitempty"`
}

var bcmID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func metricDetail(c *gin.Context) {
	ids := costIDs(optimizationScopes(who(c), false))
	var m MonitorSample
	if db.Where("resource=? and scope in ? and exists(select 1 from resources where id=monitor_samples.resource and kind in ('compute.instance','data.database','net.eip') and scope=monitor_samples.scope)", c.Param("id"), ids).Take(&m).Error != nil {
		fail(c, 404)
		return
	}
	c.JSON(200, m)
}
func monitorControl(c *gin.Context) {
	var p MonitorPlan
	if c.ShouldBindJSON(&p) != nil {
		fail(c, 400)
		return
	}
	u := who(c)
	for _, s := range optimizationScopes(u, true) {
		if s.ID != p.Scope {
			continue
		}
		if !s.Demo && p.Enabled {
			if s.Provider == "baidu" && (!bcmID.MatchString(p.UserID) || strings.HasPrefix(strings.ToUpper(p.UserID), "AKLT")) {
				fail(c, 400)
				return
			}
			var n int64
			must(db.Model(&CloudCredential{}).Where("provider=? and account=?", s.Provider, s.Account).Count(&n).Error)
			if n != 1 {
				fail(c, 409)
				return
			}
		}
		if s.Provider != "baidu" || !p.Enabled || s.Demo {
			p.UserID = ""
		}
		must(db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Save(&p).Error; e != nil {
				return e
			}
			if e := tx.Model(&MonitorSample{}).Where("scope=?", p.Scope).Updates(M{"lease": "", "next": time.Now()}).Error; e != nil {
				return e
			}
			if e := enqueueMonitors(tx); e != nil {
				return e
			}
			return tx.Create(&Audit{Actor: u.Name, Action: fmt.Sprintf("cost.monitor %d enabled=%t", p.Scope, p.Enabled)}).Error
		}))
		c.Status(204)
		return
	}
	fail(c, 403)
}
func enqueueMonitors(d *gorm.DB) error {
	return d.Exec(`insert into monitor_samples(resource,scope,next) select r.id,r.scope,now() from resources r join monitor_plans p on p.scope=r.scope where p.enabled and (r.kind='compute.instance' or (p.extended and r.kind in ('data.database','net.eip'))) and not r.paused and r.missing=0 on conflict do nothing`).Error
}
func monitorWorker(a cipher.AEAD, demo bool) {
	var next time.Time
	for {
		if time.Now().After(next) {
			if demo {
				db.Exec("insert into monitor_plans(scope,enabled,extended) select id,true,true from scopes where demo on conflict do nothing")
			}
			if e := enqueueMonitors(db); e != nil {
				log.Print("monitor scheduler unavailable")
			}
			db.Exec("delete from monitor_samples where checked<now()-interval '31 days' or not exists(select 1 from resources r where r.id=monitor_samples.resource)")
			next = time.Now().Add(time.Minute)
		}
		found, e := monitorPass(db, a, demo)
		if e != nil {
			log.Print("monitor job unavailable")
		}
		if !found || e != nil {
			time.Sleep(5 * time.Second)
		} else if !demo {
			time.Sleep(300 * time.Millisecond)
		}
	}
}
func monitorPass(d *gorm.DB, a cipher.AEAD, demo bool) (bool, error) {
	var m MonitorSample
	// Short claim, no database connection held during network I/O. A stale
	// worker cannot publish after a disable, manual refresh or lease takeover.
	lease := uuid.NewString()
	res := d.Raw(`update monitor_samples set lease=?,next=now()+interval '5 minutes' where resource=(
 select m.resource from monitor_samples m join scopes s on s.id=m.scope join monitor_plans p on p.scope=m.scope join resources r on r.id=m.resource and r.scope=s.id
 where p.enabled and s.demo=? and m.next<=now() and r.missing=0 and not r.paused and (r.kind='compute.instance' or (p.extended and r.kind in ('data.database','net.eip')))
 order by m.next,m.resource limit 1 for update of m skip locked) returning *`, lease, demo).Scan(&m)
	if res.Error != nil || res.RowsAffected == 0 {
		return false, res.Error
	}
	var s Scope
	var r Resource
	var p MonitorPlan
	if e := d.First(&s, m.Scope).Error; e != nil {
		return true, e
	}
	if e := d.Select("id,native,kind,product,fields").Where("id=? and scope=?", m.Resource, m.Scope).Take(&r).Error; e != nil {
		return true, e
	}
	if e := d.Where("scope=?", s.ID).Take(&p).Error; e != nil || !p.Enabled {
		return true, e
	}
	now := time.Now().UTC()
	end := now.Truncate(time.Hour)
	start := end.Add(-14 * 24 * time.Hour)
	if m.Checked != nil && m.Message == "" && m.Checked.After(start) && m.Checked.Before(now) {
		start = m.Checked.Truncate(time.Hour).Add(-time.Hour)
	}
	profile := metricProfile(r)
	fresh, msg := readMonitor(d, a, p, s, r.Native, start, end, profile)
	mergeMetrics(&m, fresh, end)
	m.Message = msg
	for _, metric := range profile.items {
		if m.Stats[metric.key].Count < 303 && m.Message == "" {
			m.Message = "部分指标缺失或覆盖率不足"
			break
		}
	}
	m.Checked = &now
	m.Next = now.Add(24 * time.Hour)
	m.Lease = ""
	return true, d.Model(&MonitorSample{}).Where("resource=? and lease=?", m.Resource, lease).Select("Next", "Checked", "Lease", "Stats", "Data", "Message").Updates(&m).Error
}

type metricName struct{ key, baidu, volc string }

var metrics = []metricName{
	{"cpu", "CPUUsagePercent", "CpuTotal"}, {"memory", "MemUsedPercent", "MemoryUsedUtilization"},
	{"in", "vNicInBytes", "NetInRate"}, {"out", "vNicOutBytes", "NetOutRate"},
	{"read", "vDiskReadOpCountPerSecond", "DiskReadIOPS"}, {"write", "vDiskWriteOpCountPerSecond", "DiskWriteIOPS"},
}

type metricSet struct {
	bce, namespace, sub, dimension string
	items                          []metricName
}

var databaseMetrics = []metricName{{"cpu", "CPUUsagePercent", "CpuUtilization"}, {"memory", "MemUsagePercent", "MemoryUtilization"}, {"connections", "ConnectionUsagePercent", "ConnectionUtilization"}, {"iops", "DataDiskIops", "IOPS"}}
var bandwidthMetrics = []metricName{{"egress", "WebOutBitsPerSecond", "OutRate"}, {"ingress", "WebInBitsPerSecond", "InRate"}}

func metricProfile(r Resource) metricSet {
	switch r.Kind {
	case "data.database":
		ns := "VCM_RDS_MYSQL"
		if r.Product == "RDS PostgreSQL" {
			ns = "VCM_RDS_POSTGRESQL"
		}
		return metricSet{"BCE_RDS", ns, "Instance", "InstanceId", databaseMetrics}
	case "net.eip":
		return metricSet{"BCE_EIP", "VCM_EIP", "Instance", "ResourceID", bandwidthMetrics}
	default:
		return metricSet{"BCE_BCC", "VCM_ECS", "Instance", "InstanceId", metrics}
	}
}
func (s Series) add(k string, t time.Time, v *float64, start, end time.Time) {
	if v == nil || *v < 0 || math.IsNaN(*v) || math.IsInf(*v, 0) || (k == "cpu" || k == "memory") && *v > 100 || t.Before(start) || !t.Before(end) {
		return
	}
	if s[k] == nil {
		s[k] = map[int64]float64{}
	}
	s[k][t.Truncate(time.Hour).Unix()] = *v
}
func mergeMetrics(m *MonitorSample, fresh Series, end time.Time) {
	if m.Data == nil {
		m.Data = Series{}
	}
	m.Stats = map[string]Stats{}
	for _, spec := range slices.Concat(metrics, databaseMetrics, bandwidthMetrics) {
		if m.Data[spec.key] == nil && fresh[spec.key] == nil {
			continue
		}
		k := spec.key
		if m.Data[k] == nil {
			m.Data[k] = map[int64]float64{}
		}
		for ts, v := range fresh[k] {
			m.Data[k][ts] = v
		}
		var values []float64
		var sum float64
		for ts, v := range m.Data[k] {
			if ts < end.Unix()-30*86400 || ts >= end.Unix() {
				delete(m.Data[k], ts)
				continue
			}
			if ts >= end.Unix()-14*86400 {
				values = append(values, v)
				sum += v
			}
		}
		if n := len(values); n > 0 {
			slices.Sort(values)
			m.Stats[k] = Stats{n, sum / float64(n), values[(95*n-1)/100], values[n-1]}
		}
	}
}
func readMonitor(d *gorm.DB, a cipher.AEAD, p MonitorPlan, s Scope, id string, start, end time.Time, profile metricSet) (Series, string) {
	out := Series{}
	if s.Demo {
		for i, spec := range profile.items {
			for t := start; t.Before(end); t = t.Add(time.Hour) {
				v := float64((int(t.Unix()/3600)+i*7+len(id))%55 + 5)
				if id == "i-demo-01" && i < 2 {
					v = 4 + math.Mod(v, 7)
				}
				if i > 1 {
					v *= 100
				}
				out.add(spec.key, t, &v, start, end)
			}
		}
		return out, ""
	}
	var cred CloudCredential
	if a == nil || d.Where("provider=? and account=?", s.Provider, s.Account).Take(&cred).Error != nil {
		return nil, "未找到托管凭据"
	}
	k, e := cred.unlock(a)
	if e != nil || checkAccount(d, s, digest(k.Access)) != nil {
		return nil, "账号绑定校验失败"
	}
	if s.Provider == "baidu" {
		if !bcmID.MatchString(p.UserID) || !bcmID.MatchString(s.Region) || !bcmID.MatchString(id) {
			return nil, "请核对 BCM 用户 ID 和地域"
		}
		cli, e := bcm.NewClient(k.Access, k.Secret, "https://bcm."+s.Region+".baidubce.com")
		if e != nil {
			return nil, "BCM 初始化失败"
		}
		timeout := 20 * time.Second
		cli.Config.HTTPClientTimeout = &timeout
		var names []string
		for _, spec := range profile.items {
			names = append(names, spec.baidu)
		}
		result, e := cli.BatchGetMetricData(&model.BatchGetMetricDataRequest{UserId: p.UserID, Scope: profile.bce, MetricNames: names, Dimensions: map[string]string{"InstanceId": id}, Statistics: []string{"average"}, PeriodInSecond: 3600, StartTime: start.Format(time.RFC3339), EndTime: end.Format(time.RFC3339)})
		if e != nil || result == nil || result.Code != "OK" {
			return nil, "BCM 查询失败，请核对用户 ID、地域和监控读取权限"
		}
		parseBCM(out, result, id, start, end, profile)
	} else {
		for _, spec := range profile.items {
			req := volcMetricRequest(k, s.Region, id, spec.volc, start, end, profile)
			res, e := monitorHTTP.Do(req)
			if e != nil {
				return out, "火山云监控连接失败"
			}
			if res.StatusCode == 200 {
				e = parseVolc(out, res.Body, spec.key, spec.volc, id, start, end, profile)
			}
			res.Body.Close()
			time.Sleep(150 * time.Millisecond)
			if e != nil || res.StatusCode != 200 {
				if res.StatusCode == 403 || res.StatusCode == 429 {
					return out, "监控权限不足或接口限流"
				}
				continue
			}
		}
	}
	if len(out) == 0 {
		return nil, "未取得监控点，请检查监控权限、指标和采集插件"
	}
	if len(out) < len(profile.items) {
		return out, "部分指标未返回，已保留既有历史"
	}
	return out, ""
}
func parseBCM(out Series, result *model.BatchGetMetricDataResponse, id string, start, end time.Time, profile metricSet) {
	for _, row := range result.SuccessList {
		if row == nil {
			continue
		}
		match := true
		for _, dim := range row.Dimensions {
			if dim != nil && dim.Name == "InstanceId" && dim.Value != id {
				match = false
			}
		}
		if !match {
			continue
		}
		for _, spec := range profile.items {
			if spec.baidu == row.MetricName {
				for _, pt := range row.DataPoints {
					if pt != nil {
						if ts, e := time.Parse(time.RFC3339, pt.Timestamp); e == nil {
							out.add(spec.key, ts, pt.Average, start, end)
						}
					}
				}
			}
		}
	}
}

var monitorHTTP = &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func volcMetricRequest(k cloudKeys, region, id, name string, start, end time.Time, profile metricSet) *http.Request {
	body := M{"Namespace": profile.namespace, "SubNamespace": profile.sub, "MetricName": name, "Period": "3600s", "StartTime": start.Unix(), "EndTime": end.Unix(), "StatisticsMethods": []string{"avg"}, "Instances": []M{{"Dimensions": []M{{"Name": profile.dimension, "Value": id}}}}}
	req, _ := http.NewRequest("POST", "https://open.volcengineapi.com/?Action=GetMetricData&Version=2018-01-01", strings.NewReader(encoded(body)))
	req.Header.Set("Content-Type", "application/json")
	cred := base.Credentials{Service: "cloudmonitor", Region: region, AccessKeyID: k.Access, SecretAccessKey: k.Secret}
	return cred.Sign(req)
}
func parseVolc(out Series, reader io.Reader, key, name, id string, start, end time.Time, profile metricSet) error {
	var payload struct {
		ResponseMetadata struct{ Error any }
		Result           struct {
			Data struct {
				MetricName        string
				MetricDataResults []struct {
					Dimensions []struct{ Name, Value string }
					DataPoints []struct {
						Timestamp int64
						Value     *float64
					}
				}
			}
		}
	}
	if e := json.NewDecoder(io.LimitReader(reader, 4<<20)).Decode(&payload); e != nil {
		return e
	}
	data := payload.Result.Data
	if payload.ResponseMetadata.Error != nil || data.MetricName != "" && data.MetricName != name {
		return errors.New("metric mismatch")
	}
	for _, row := range data.MetricDataResults {
		for _, dim := range row.Dimensions {
			if strings.EqualFold(dim.Name, profile.dimension) && dim.Value == id {
				for _, point := range row.DataPoints {
					out.add(key, time.Unix(point.Timestamp, 0), point.Value, start, end)
				}
			}
		}
	}
	return nil
}
