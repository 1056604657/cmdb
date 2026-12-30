package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type costTransport func(*http.Request) (*http.Response, error)

func (f costTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestCostContracts(t *testing.T) {
	k := cloudKeys{Access: "test", Secret: "test"}
	job := CostJob{Period: "2026-04", Book: "bill"}
	for _, tc := range []struct {
		op, response string
		want         int64
	}{
		{"prepay", `{"pageNo":1,"totalCount":1,"bills":[{"serviceType":"BCC","financePrice":123.456789,"tag":"env=prod","cash":100}]}`, 123456789},
		{"items", `{"totalCount":1,"bills":[{"serviceType":"BOS","financePrice":-2,"tag":"env:prod"}]}`, -2000000},
		{"ListBillDetail", `{"Result":{"Total":1,"List":[{"Product":"ECS","PayableAmount":"0.08","RealValue":"0","Tag":"[{\"Key\":\"env\",\"Value\":\"prod\"}]" }]}}`, 80000},
		{"share", `{"totalCount":1,"bills":[{"serviceType":"BCC","shareFinancePrice":3.1,"tag":"env=prod"}]}`, 3100000},
		{"ListAmortizedCostBillDetail", `{"Result":{"Total":1,"List":[{"Product":"ECS","DailyAmortizedPayableAmount":"2.3","Tag":"env=prod"}]}}`, 2300000},
	} {
		if tc.op == "share" || tc.op == "ListAmortizedCostBillDetail" {
			job.Book = "share"
		}
		client := &http.Client{Transport: costTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "https" || r.Header.Get("Authorization") == "" {
				t.Fatal("unsigned")
			}
			if r.Method == "POST" {
				b, _ := io.ReadAll(r.Body)
				if !bytes.Contains(b, []byte(job.Period)) {
					t.Fatal("missing period")
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
		})}
		l, e := billPages(client, k, job, tc.op)
		if e != nil || len(l) != 1 || l[0].Due != tc.want || l[0].Tags["env"] != "prod" {
			t.Fatal(tc.op, e, l)
		}
	}
	for _, r := range []billRow{{"Product": "ECS", "Currency": "USD", "PayableAmount": "1"}, {"Product": "ECS"}, {"Product": "ECS", "PayableAmount": "bad"}} {
		if _, e := normalizeBill(r, false, false); e == nil {
			t.Fatal(r)
		}
	}
	client := &http.Client{Transport: costTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"totalCount":2,"bills":[{"serviceType":"BCC","shareFinancePrice":3}]}`))}, nil
	})}
	if _, e := billPages(client, k, job, "share"); e == nil {
		t.Fatal("duplicate page accepted")
	}
	l := CostLine{Bill: "b", CostAmount: CostAmount{Due: 3, Paid: 2}}
	a, b := l, l
	a.Due = 1
	b.Due = 2
	merged, msg := mergeCharges([]CostLine{l}, []CostLine{a, b})
	if msg != "" || len(merged) != 2 || merged[0].Paid+merged[1].Paid != 2 {
		t.Fatal(merged)
	}
	if rows, msg := mergeCharges([]CostLine{l}, []CostLine{a}); msg == "" || len(rows) != 1 || rows[0].Due != 3 {
		t.Fatal("unreconciled charge")
	}
}
func TestCostDatabase(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL")
	}
	root, e := gorm.Open(postgres.Open(url))
	must(e)
	schema := "cost_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must(root.Exec("CREATE SCHEMA " + schema).Error)
	defer root.Exec("DROP SCHEMA " + schema + " CASCADE")
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	old := db
	defer func() { db = old }()
	db, e = gorm.Open(postgres.Open(url + sep + "search_path=" + schema))
	must(e)
	pool, _ := db.DB()
	pool.SetMaxOpenConns(12)
	defer pool.Close()
	t.Setenv("CMDB_BOOTSTRAP", uuid.NewString())
	t.Setenv("CMDB_DEMO", "1")
	must(bootstrap(db))
	must(bootstrap(db))
	t.Run("optimization", checkOptimization)
	now := time.Now().Add(-time.Minute)
	must(scheduleCosts(db, now, true))
	must(scheduleCosts(db, now, true))
	for i := 0; ; i++ {
		ok, e := costPass(db, nil, true)
		must(e)
		if !ok {
			if i != 56 {
				t.Fatal(i)
			}
			break
		}
	}
	t.Run("savings", checkSavings)
	u := principal{Perm: map[uint][]string{1: actions}}
	rt := gin.New()
	rt.Use(func(c *gin.Context) { c.Set("user", u) })
	rt.GET("/", costReport)
	rt.POST("/", costSync)
	path := "/?from=" + costMonth(now, -12) + "&to=" + costMonth(now, -1) + "&month=" + costMonth(now, -1)
	get := func(extra string, status int) []byte {
		w := httptest.NewRecorder()
		rt.ServeHTTP(w, httptest.NewRequest("GET", path+extra, nil))
		if w.Code != status {
			t.Errorf("status %d %s", w.Code, extra)
		}
		if strings.Contains(w.Body.String(), "demo-volc") {
			t.Error("account leak")
		}
		return w.Body.Bytes()
	}
	get("&scope=2", 403)
	var overview struct {
		Series []struct {
			Period string
			Amount int64
		}
	}
	must(json.Unmarshal(get("&group=tag&key=service&tag=env=prod&tag=service=api", 200), &overview))
	var total int64
	for _, r := range overview.Series {
		if r.Period == costMonth(now, -1) {
			total += r.Amount
		}
	}
	var detail struct{ Sums struct{ Amount int64 } }
	must(json.Unmarshal(get("&view=detail&tag=env=prod&tag=service=api", 200), &detail))
	if total == 0 || total != detail.Sums.Amount {
		t.Fatal(total, detail)
	}
	get("&view=delta&untagged=1", 200)
	get("&view=detail&metric=share", 200)
	data := get("&view=export", 200)
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	must(e)
	sheet, e := z.Open("xl/worksheets/sheet1.xml")
	must(e)
	raw, e := io.ReadAll(sheet)
	must(e)
	if !bytes.Contains(raw, []byte("demo-bce")) {
		t.Fatal("empty workbook")
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); get("&metric=paid", 200) }()
	}
	wg.Wait()
	period := costMonth(now, -1)
	w := httptest.NewRecorder()
	rt.ServeHTTP(w, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"scope":1,"period":"%s"}`, period))))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	for range 2 {
		ok, e := costPass(db, nil, true)
		must(e)
		if !ok {
			t.Fatal("retry missing")
		}
	}
	var sum int64
	must(db.Model(&CostLine{}).Where(costWhere, 1, period, "bill").Select("sum(due)").Scan(&sum).Error)
	must(db.Model(&Scope{}).Where("id=1").Update("demo", false).Error)
	must(db.Model(&CostJob{}).Where(costWhere, 1, period, "bill").Update("due", now).Error)
	_, e = costPass(db, nil, false)
	must(e)
	var after int64
	must(db.Model(&CostLine{}).Where(costWhere, 1, period, "bill").Select("sum(due)").Scan(&after).Error)
	if after != sum || !bytes.Contains(get("", 200), []byte("failed")) {
		t.Fatal("failed refresh erased prior snapshot")
	}
	u.Perm[1] = []string{"asset.read", "cost.read"}
	get("&view=export", 403)
	get("&view=detail", 403)
	get("&view=delta", 403)
	must(db.Create(&Scope{Provider: "baidu", Account: "demo-bce", Region: "gz"}).Error)
	get("", 403)
}
