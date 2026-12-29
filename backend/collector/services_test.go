package collector

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestServiceContracts(t *testing.T) {
	b := Worker{"baidu", "bj", "test", "test", ""}
	v := Worker{"volcengine", "cn-beijing", "test", "test", ""}
	for _, c := range []struct {
		w                      Worker
		op, method, host, path string
		p                      M
	}{
		{v, "vtls", "GET", "tls-cn-beijing.volces.com", "/DescribeProjects", M{"PageNumber": 1, "PageSize": 50}},
		{b, "bstore", "POST", "bls-log.bj.baidubce.com", "/v2/logstore/list", M{"pageNo": 1}},
		{b, "bcfcinfo", "GET", "cfc.bj.baidubce.com", "/v1/functions/pic-1/configuration", M{"functionName": "pic-1"}},
	} {
		req, e := c.w.request(c.op, c.p)
		if e != nil {
			t.Fatal(e)
		}
		if req.Method != c.method || req.URL.Host != c.host || req.URL.Path != c.path || req.Header.Get("Authorization") == "" {
			t.Fatal(c.op, req.URL)
		}
		if c.op == "vtls" && (req.URL.Query().Get("PageSize") != "50" || req.Header.Get("x-tls-apiversion") != "0.3.0") {
			t.Fatal("TLS pagination or version")
		}
		if c.op == "bstore" {
			body, _ := io.ReadAll(req.Body)
			if string(body) != `{"pageNo":1}` {
				t.Fatal(string(body))
			}
		}
	}
	if _, e := b.request("bcfcinfo", M{"functionName": "../other"}); e == nil {
		t.Fatal("invalid path accepted")
	}
}
func TestServicePaging(t *testing.T) {
	for _, op := range []string{"bcfc", "vtls"} {
		for _, broken := range []bool{false, true} {
			base := Replay(Ops[op].Provider)
			pages := 0
			_, _, report, _ := CollectAll(Ops[op].Provider, "", func(s string, p M) (M, error) {
				if op != s {
					return base(s, p)
				}
				pages++
				if s == "bcfc" {
					if pages == 1 {
						return M{"Functions": []any{M{"FunctionName": "bj-thumbnail"}}, "NextMarker": "more"}, nil
					}
					if p["Marker"] != "more" {
						t.Fatal(p)
					}
					if broken {
						return M{"Functions": []any{M{}}, "NextMarker": "more"}, nil
					}
					return M{"Functions": []any{}}, nil
				}
				if p["PageNumber"] != pages {
					t.Fatal(p)
				}
				total := 2.
				if broken && pages == 2 {
					total = 3
				}
				return M{"Total": total, "Projects": []any{M{"ProjectId": str(pages), "ProjectName": "name"}}}, nil
			}, true)
			if pages != 2 || (report[Ops[op].Product].Status == "failed") != broken {
				t.Fatal(op, pages, report[Ops[op].Product])
			}
		}
	}
}
func TestSettingsIsolation(t *testing.T) {
	for _, bad := range []string{"vrdsparams", "bredisbackup"} {
		prov := Ops[bad].Provider
		base := Replay(prov)
		assets, _, rep, _ := CollectAll(prov, "", func(s string, p M) (M, error) {
			if s == bad {
				if s == "vrdsparams" {
					return M{"Result": M{"InstanceId": "wrong", "Parameters": []any{}}}, nil
				}
				return nil, errors.New("unavailable")
			}
			return base(s, p)
		}, true)
		owner, sibling, failed := "RDS MySQL", "RDS MySQL Backup", "RDS MySQL Parameters"
		if bad == "bredisbackup" {
			owner, sibling, failed = "SCS", "SCS Parameters", "SCS Backup"
		}
		found := map[string]bool{}
		for _, a := range assets {
			found[a.Product] = true
		}
		if !found[owner] || !found[sibling] || rep[bad].Status != "failed" || rep.Held(owner, "") || !rep.Held(failed, "") {
			t.Fatal(bad, rep[bad])
		}
	}
}
func TestServiceRedactionAndAmbiguity(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		base := Replay(provider)
		assets, _, _, err := CollectAll(provider, "", func(s string, p M) (M, error) {
			d, e := base(s, p)
			switch s {
			case "bcfcinfo":
				d["Environment"] = M{"API_KEY": "private-test"}
			case "bstore":
				d["totalCount"] = 2.
				d["result"] = append(array(d["result"]), M{"project": "another", "logStoreName": "bj-function-logs"})
			case "brdsparams":
				d["parameters"] = append(array(d["parameters"]), M{"name": "password", "value": "private-test"}, M{"name": "timeout", "value": "private-test"})
			case "vrabbitinfo":
				obj(d["Result"])["Endpoints"] = []any{M{"InternalEndpoint": "amqp://user:private-test@host"}}
			}
			return d, e
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		data, e := json.Marshal(assets)
		if e != nil || strings.Contains(string(data), "private-test") {
			t.Fatal(provider, "unsafe fields")
		}
		ambiguous := false
		for _, a := range assets {
			if a.Kind == "compute.function" {
				for _, l := range a.Links {
					if l.Relation == "配置日志集" {
						ambiguous = l.Reason != ""
					}
				}
			}
		}
		if provider == "baidu" && !ambiguous {
			t.Fatal("ambiguous store")
		}
	}
}
