package main

import (
	"encoding/json"
	"github.com/1056604657/cmdb/backend/collector"
	"github.com/baidubce/bce-sdk-go/services/bcm/model"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMonitorContract(t *testing.T) {
	start := time.Unix(1800000000, 0).UTC()
	end := start.Add(2 * time.Hour)
	var b model.BatchGetMetricDataResponse
	must(json.Unmarshal([]byte(`{"code":"OK","successList":[{"metricName":"CPUUsagePercent","dimensions":[{"name":"InstanceId","value":"i"}],"dataPoints":[{"timestamp":"`+start.Format(time.RFC3339)+`","average":0}]},{"metricName":"MemUsedPercent","dimensions":[{"name":"InstanceId","value":"other"}],"dataPoints":[{"timestamp":"`+start.Format(time.RFC3339)+`","average":22}]}]}`), &b))
	points := Series{}
	parseBCM(points, &b, "i", start, end, metricProfile(Resource{}))
	if len(points["cpu"]) != 1 || len(points["memory"]) != 0 {
		t.Fatal(points)
	}
	req := volcMetricRequest(cloudKeys{"a", "b"}, "cn-beijing", "i", "CpuTotal", start, end, metricProfile(Resource{}))
	if req.Header.Get("Authorization") == "" || req.URL.Query().Get("Action") != "GetMetricData" {
		t.Fatal("request signing")
	}
	must(parseVolc(points, strings.NewReader(`{"Result":{"Data":{"MetricName":"CpuTotal","MetricDataResults":[{"Dimensions":[{"Name":"InstanceId","Value":"i"}],"DataPoints":[{"Timestamp":1800003600,"Value":20},{"Timestamp":1800007200,"Value":40},{"Timestamp":1800000000,"Value":null}]}]}}}`), "cpu", "CpuTotal", "i", start, end, metricProfile(Resource{})))
	m := MonitorSample{}
	mergeMetrics(&m, points, end)
	mergeMetrics(&m, points, end)
	if m.Stats["cpu"] != (Stats{2, 10, 20, 20}) {
		t.Fatal(m)
	}
	mergeMetrics(&m, nil, end.Add(31*24*time.Hour))
	if len(m.Stats) != 0 || len(m.Data["cpu"]) != 0 {
		t.Fatal("expired")
	}
}
func idleFixture() (Run, []Resource) {
	now := time.Now()
	r := Run{Scope: 1, ID: 1, Finished: &now, Results: collector.Report{}}
	for _, k := range []string{"BCC", "CDS", "NAT", "ENI", "EIP", "BLB", "storage.snapshot"} {
		r.Results[k] = collector.Result{Status: "ok"}
	}
	var rows []Resource
	for _, v := range [][3]string{{"disk", "storage.disk", "CDS"}, {"ip", "net.eip", "EIP"}, {"lb", "lb.instance", "BLB"}, {"snap", "storage.snapshot", "CDS"}, {"vm", "compute.instance", "BCC"}, {"group", "lb.group", "BLB"}, {"member", "lb.member", "BLB"}} {
		rows = append(rows, Resource{ID: v[0], Native: v[0], Key: v[0], Scope: 1, Batch: 1, Kind: v[1], Product: v[2], Fields: M{"state": "Available"}})
	}
	rows[1].Fields["address"] = "192.0.2.10"
	rows[3].Fields["volume_ref"] = "archived"
	return r, rows
}
func TestIdleEvidence(t *testing.T) {
	run, rows := idleFixture()
	if l := idleEvidence(run, rows, nil); len(l) != 4 {
		t.Fatal(l)
	}
	rows[4].Fields["public_ip"] = "192.0.2.10"
	rows[3].Fields["volume_ref"] = "disk"
	edges := []Edge{{Src: "vm", Dst: "disk"}, {Src: "group", Dst: "lb"}, {Src: "member", Dst: "group"}}
	if l := idleEvidence(run, rows, edges); len(l) != 0 {
		t.Fatal(l)
	}
	run, rows = idleFixture()
	run.Results["CDS"] = collector.Result{Status: "failed"}
	rows[1].Sources = map[string]M{"state": {"retained": true}}
	rows[2].Paused = true
	if l := idleEvidence(run, rows, nil); len(l) != 0 {
		t.Fatal(l)
	}
}
func checkOptimization(t *testing.T) {
	run, rows := idleFixture()
	now := time.Now()
	for i := 0; i <= 7; i++ {
		stamp := now.AddDate(0, 0, i-7)
		run.Finished = &stamp
		must(observeIdle(db, run, rows, nil))
	}
	var w IdleWatch
	must(db.Where("resource='disk'").Take(&w).Error)
	if w.Last.Sub(w.First) != 7*24*time.Hour {
		t.Fatal(w)
	}
	later := now.AddDate(0, 0, 2)
	run.Finished = &later
	must(observeIdle(db, run, rows, nil))
	must(db.Where("resource='disk'").Take(&w).Error)
	if !w.First.Equal(w.Last) {
		t.Fatal("gap not reset")
	}
	must(observeIdle(db, run, nil, nil))
	u := principal{Perm: map[uint][]string{1: actions}}
	rt := gin.New()
	rt.Use(func(c *gin.Context) { c.Set("user", u) })
	rt.GET("/opt", optimization)
	rt.GET("/points/:id", metricDetail)
	rt.POST("/plan", monitorControl)
	call := func(path, payload string, status int) string {
		method := "GET"
		if payload != "" {
			method = "POST"
		}
		resp := httptest.NewRecorder()
		rt.ServeHTTP(resp, httptest.NewRequest(method, path, strings.NewReader(payload)))
		if resp.Code != status || strings.Contains(resp.Body.String(), "demo-volc") {
			t.Fatalf("%s status %d", path, resp.Code)
		}
		return resp.Body.String()
	}
	call("/plan", `{"Scope":2,"Enabled":true}`, 403)
	call("/plan", `{"Scope":1,"Enabled":true}`, 204)
	ok, e := monitorPass(db, nil, true)
	must(e)
	if !ok {
		t.Fatal("job missing")
	}
	var m MonitorSample
	must(db.Where("checked is not null").Take(&m).Error)
	if m.Stats["cpu"].Count != 336 {
		t.Fatal(m.Stats)
	}
	if !strings.Contains(call("/opt", "", 200), `"Count":336`) {
		t.Fatal("stats unavailable")
	}
	call("/points/"+m.Resource, "", 200)
	must(db.Model(&MonitorSample{}).Where("scope=1").Updates(M{"lease": "orphan", "next": time.Now().Add(-time.Minute)}).Error)
	ok, e = monitorPass(db, nil, true)
	must(e)
	if !ok {
		t.Fatal("lease recovery")
	}
	call("/plan", `{"Scope":1,"Enabled":false}`, 204)
	ok, e = monitorPass(db, nil, true)
	must(e)
	if ok {
		t.Fatal("disabled plan")
	}
	u.Perm[1] = []string{"asset.read", "cost.read", "cost.detail"}
	call("/opt", "", 403)
	call("/points/"+m.Resource, "", 404)
}
