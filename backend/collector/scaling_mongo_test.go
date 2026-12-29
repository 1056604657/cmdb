package collector

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestScalingMongoBoundaries(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		replay := Replay(provider)
		assets, _, report, err := CollectAll(provider, "", func(op string, p M) (M, error) {
			d, err := replay(op, p)
			switch op {
			case "basnodes":
				if p["groupid"] != "asg-1" || p["pageSize"] != 50 {
					t.Fatal(p)
				}
			case "vasnodes":
				if p["ScalingGroupId"] != "asg-1" {
					t.Fatal(p)
				}
			case "bmongo":
				if p["manner"] != "marker" {
					t.Fatal(p)
				}
			case "bmongoinfo":
				d["connectionString"] = "PRIVATE"
				d["publicConnectionString"] = "PRIVATE"
			case "vmongoinfo":
				obj(field(d, "Result.DBInstance"))["PrivateEndpoint"] = "PRIVATE"
			}
			return d, err
		}, true)
		if err != nil || report["mongo"].Count != 2 || report["scaling"].Count != 2 {
			t.Fatal(provider, report, err)
		}
		raw, err := json.Marshal(assets)
		if err != nil || strings.Contains(string(raw), "PRIVATE") {
			t.Fatal("unexpected secret or encoding failure")
		}
		g := assets[key("compute.scaling", "", "asg-1")]
		member := assets[key("compute.scaling_member", "asg-1", "i-demo-01")]
		if g == nil || member == nil {
			t.Fatal("missing group or member")
		}
		g.Fields["vpc_ref"] = "unrelated"
		reconcile(assets)
		for _, a := range []*Asset{g, member} {
			conflict := false
			for _, l := range a.Links {
				if l.Relation == "伸缩主机" || l.Relation == "关联负载均衡" {
					conflict = l.Reason != ""
				}
			}
			if !conflict {
				t.Fatal("incorrect cross-VPC link", a.Kind)
			}
		}
	}
}

func TestScalingPaginationAndQuarantine(t *testing.T) {
	for _, bad := range []bool{false, true} {
		replay := Replay("baidu")
		items, counts, report, err := CollectAll("baidu", "bj", func(op string, p M) (M, error) {
			if op != "basnodes" {
				return replay(op, p)
			}
			page := p["pageNo"].(int)
			id := "i-demo-01"
			if page == 2 && !bad {
				id = "i-demo-02"
			}
			return M{"pageNo": float64(page), "totalCount": 2.0, "result": []any{M{"instanceId": id, "status": "RUNNING"}}}, nil
		}, true)
		if err != nil || counts["basnodes"]["pages"] != 2 || report["mongo"].Count != 2 {
			t.Fatal(err, counts)
		}
		if bad {
			if report["scaling"].Status != "failed" || items[key("compute.scaling", "", "asg-1")] != nil {
				t.Fatal("duplicate page was published")
			}
		} else if report["scaling"].Count != 3 {
			t.Fatal(report)
		}
	}
}

func TestReadRetryPolicy(t *testing.T) {
	w := Worker{"baidu", "bj", "test", "test", ""}
	for _, tc := range []struct {
		code     int
		body     string
		retry    string
		attempts int
		ok       bool
	}{
		{429, "", "3", 2, true}, {503, "", "", 2, true}, {408, "", "", 2, true}, {200, "{", "", 2, true}, {403, "", "", 1, false}, {429, "", "120", 1, false}, {400, `{"code":"Throttling"}`, "", 2, true},
	} {
		calls := 0
		var delays []time.Duration
		_, err := w.fetchHTTP("bas", M{"pageNo": 1}, storageTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			code, body := tc.code, tc.body
			if calls > 1 {
				code, body = 200, `{"pageNo":1,"result":[],"totalCount":0}`
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Retry-After": []string{tc.retry}}, Request: req}, nil
		}), func(d time.Duration) { delays = append(delays, d) })
		if (err == nil) != tc.ok || calls != tc.attempts || tc.retry == "3" && delays[1] != 3*time.Second {
			t.Fatal(tc, calls, err, delays)
		}
	}
}
