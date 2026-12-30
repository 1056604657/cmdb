package main

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSizingAndForecast(t *testing.T) {
	now := time.Date(2026, 4, 11, 0, 0, 0, 0, cn)
	if v := forecast(100, now, now); v == nil || *v != 300 {
		t.Fatal(v)
	}
	if forecast(100, now.AddDate(0, 0, -9), now) != nil {
		t.Fatal("too early")
	}
	r := Resource{Kind: "compute.instance", ID: "i", Product: "ECS", Fields: M{"state": "running", "vcpus": 8, "memory": 32768}}
	p := MonitorPlan{Enabled: true, Extended: true}
	m := MonitorSample{Checked: &now, Stats: map[string]Stats{}}
	for _, s := range slicesForTest() {
		m.Stats[s.key] = Stats{Count: 336, P95: 10, Peak: 20}
	}
	check := func(want bool) {
		t.Helper()
		d := suggestion(r, m, p, IdleWatch{}, now, true)
		if d.Eligible != want {
			t.Fatalf("expected %v %+v", want, d)
		}
	}
	check(true)
	r.Fields["tags"] = M{"env": "dr"}
	check(false)
	delete(r.Fields, "tags")
	m.Stats["memory"] = Stats{Count: 302, P95: 10, Peak: 20}
	check(false)
	m.Stats["memory"] = Stats{Count: 336, P95: 10, Peak: 95}
	check(false)
	m.Stats["memory"] = Stats{Count: 336, P95: 10, Peak: 20}
	r.Kind = "data.database"
	r.Fields["cpu_count"] = 8
	check(true)
	m.Stats["iops"] = Stats{Count: 336, Peak: 101}
	check(false)
	r.Kind = "net.eip"
	r.Fields["bandwidth_mbps"] = 100
	r.Fields["billing_method"] = "ByBandwidth"
	check(true)
	r.Fields["shared_bandwidth"] = "shared"
	check(false)
}
func slicesForTest() []metricName {
	return append(append(append([]metricName{}, metrics...), databaseMetrics...), bandwidthMetrics...)
}
func checkSavings(t *testing.T) {
	u := principal{Perm: map[uint][]string{1: actions}}
	rt := gin.New()
	rt.Use(func(c *gin.Context) { c.Set("user", u) })
	rt.GET("/o", optimization)
	rt.POST("/d", decision)
	rt.POST("/v", verifySaving)
	rt.POST("/b", setBudget)
	rt.GET("/b", budgets)
	call := func(path string, payload M, status int) []byte {
		t.Helper()
		method := "POST"
		if payload == nil {
			method = "GET"
		}
		w := httptest.NewRecorder()
		rt.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewBufferString(encoded(payload))))
		if w.Code != status || bytes.Contains(w.Body.Bytes(), []byte("demo-volc")) {
			t.Fatalf("%s status %d expected %d", path, w.Code, status)
		}
		return w.Body.Bytes()
	}
	now := time.Now()
	b := M{"Scope": 1, "Period": costMonth(now, 0), "Limit": "1000", "Threshold": 80}
	call("/b", b, 204)
	call("/b", b, 204)
	if !bytes.Contains(call("/b", nil, 200), []byte("1000000000")) {
		t.Fatal("budget")
	}
	must(db.Model(&MonitorPlan{}).Where("scope=1").Update("enabled", true).Error)
	for i := 0; i < 20; i++ {
		found, e := monitorPass(db, nil, true)
		must(e)
		if !found {
			break
		}
	}
	var a Resource
	must(db.Where("scope=1 and native='i-demo-01' and kind='compute.instance'").Take(&a).Error)
	read := func() Suggestion {
		var x struct{ Suggestions map[string]Suggestion }
		must(json.Unmarshal(call("/o", nil, 200), &x))
		return x.Suggestions[a.ID]
	}
	offer := read()
	if !offer.Eligible || offer.Baseline == nil || !offer.Renewal {
		t.Fatalf("%+v", offer)
	}
	in := M{"Resource": a.ID, "Status": "snooze", "Note": "test"}
	call("/d", in, 204)
	call("/d", in, 409)
	must(db.Model(&SavingDecision{}).Where("resource=?", a.ID).Update("created_at", now.AddDate(0, 0, -31)).Error)
	if read().Status != "open" {
		t.Fatal("snooze expiry")
	}
	in["Version"] = read().ID
	in["Status"] = "working"
	in["Quote"] = "10"
	call("/d", in, 204)
	x := read()
	if x.Quote == nil || *x.Quote != 10000000 {
		t.Fatal("quote not saved")
	}
	in["Version"] = x.ID
	in["Status"] = "done"
	call("/d", in, 204)
	x = read()
	if len(x.Savings) != 0 {
		t.Fatal("partial month counted")
	}
	must(db.Model(&SavingDecision{}).Where("id=?", x.ID).Updates(M{"created_at": now.AddDate(0, -2, -2), "period": costMonth(now, -3), "baseline": *x.Baseline + 2000000}).Error)
	month := costMonth(now, -1)
	if read().Savings[month] != 2000000 {
		t.Fatal("difference mismatch")
	}
	v := M{"Resource": a.ID, "Month": month, "Value": "3", "Decision": x.ID, "Note": "test"}
	call("/v", v, 409)
	v["Value"] = "1.5"
	call("/v", v, 204)
	call("/v", v, 409)
	if !bytes.Contains(call("/o", nil, 200), []byte(`"Value":1500000`)) {
		t.Fatal("missing verified amount")
	}
	released := SavingDecision{Scope: 1, Resource: "released-demo", Native: "released-disk", Product: "CDS", Rule: "idle", Status: "done", Book: "bill", Baseline: x.Baseline, CreatedAt: now.AddDate(0, -2, -3)}
	must(db.Create(&released).Error)
	z := M{"Resource": released.Resource, "Month": month, "Value": "0.01", "Decision": released.ID, "Note": "release", "ConfirmedZero": true}
	call("/v", z, 409)
	must(db.Create(&Edition{Scope: 1, Resource: released.Resource, Archived: true, First: 1}).Error)
	z["ConfirmedZero"] = false
	call("/v", z, 409)
	z["ConfirmedZero"] = true
	call("/v", z, 204)
	u.Perm[1] = []string{"asset.read", "cost.read", "cost.detail", "relation.read"}
	call("/d", in, 403)
	call("/v", v, 403)
	call("/b", b, 403)
}
