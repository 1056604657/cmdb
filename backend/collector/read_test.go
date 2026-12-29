package collector

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestParity(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		w := Worker{p, "bj", "dummy", "dummy", "test"}
		replay := Replay(p)
		a, c, e := Collect(p, func(s string, m M) (M, error) {
			if s == "vbuckets" {
				return replay(s, m)
			}
			r, e := w.request(s, clone(m))
			if e != nil || r.Header.Get("Authorization") == "" || r.URL.Scheme != "https" {
				t.Fatal(s, e)
			}
			return replay(s, m)
		})
		if e != nil {
			t.Fatal(e)
		}
		b, _ := os.ReadFile(p + ".golden.json")
		var want []Asset
		json.Unmarshal(b, &want)
		t.Log(p, len(a), len(c))
		for name, op := range Ops {
			if op.Provider == p && c[name] == nil {
				t.Errorf("uncovered %s", name)
			}
		}
		for _, x := range a {
			for _, l := range x.Links {
				if a[l.Target] == nil {
					t.Errorf("dangling %v", l)
				}
			}
		}
		for _, v := range want {
			x := a[v.Key()]
			if x == nil {
				t.Fatal(v.Key())
			}
			for k, val := range v.Fields {
				if !reflect.DeepEqual(x.Fields[k], val) {
					t.Fatalf("%s %v vs %v", v.Key(), x, v.Fields)
				}
			}
		}
		if len(c) != map[string]int{"baidu": 80, "volcengine": 89}[p] || len(a) != map[string]int{"baidu": 90, "volcengine": 110}[p] {
			t.Fatal(p, len(c), len(a))
		}
	}
}
func TestBrokenPage(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		_, _, e := Collect(p, func(string, M) (M, error) {
			return M{"instances": []any{}, "isTruncated": true, "Result": M{"Instances": []any{}, "NextToken": "bad"}}, nil
		})
		if e == nil {
			t.Fatal(p)
		}
	}
}

func TestPagination(t *testing.T) {
	for _, v := range []struct {
		s     string
		arg   string
		first M
		last  M
	}{
		{"blist", "marker", M{"instances": []any{M{}}, "isTruncated": true, "nextMarker": "m"}, M{"instances": []any{M{}}, "isTruncated": false}},
		{"vlist", "NextToken", M{"Result": M{"Instances": []any{M{}}, "NextToken": "m"}}, M{"Result": M{"Instances": []any{M{}}}}},
		{"bccecluster", "pageNo", M{"clusterPage": M{"clusterList": []any{M{}}, "pageNo": 1.0, "totalCount": 2.0}}, M{"clusterPage": M{"clusterList": []any{M{}}, "pageNo": 2.0, "totalCount": 2.0}}},
		{"vdisk", "PageNumber", M{"Result": M{"Volumes": []any{M{}}, "PageNumber": 1.0, "TotalCount": 2.0}}, M{"Result": M{"Volumes": []any{M{}}, "PageNumber": 2.0, "TotalCount": 2.0}}},
	} {
		calls := 0
		r := reader{provider: Ops[v.s].Provider, counts: map[string]M{}, fetch: func(s string, m M) (M, error) {
			calls++
			if calls == 1 {
				return v.first, nil
			}
			if calls > 2 || m[v.arg] != "m" && m[v.arg] != 2 {
				t.Fatal(v.s, m)
			}
			return v.last, nil
		}}
		if len(r.rows(v.s)) != 2 || calls != 2 {
			t.Fatal(v.s)
		}
	}
}
func TestLinks(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		a, _, err := Collect(p, Replay(p))
		if err != nil {
			t.Fatal(err)
		}
		count := map[string]int{}
		for _, x := range a {
			for _, l := range x.Links {
				count[l.Relation]++
				if x.ID() == "node-4" && l.Relation == "运行于" || x.ID() == "r-2" && l.Relation == "转发至" {
					t.Fatal(x.ID())
				}
			}
		}
		if count["运行于"] != 3 || count["所属子网"] != map[string]int{"baidu": 23, "volcengine": 24}[p] || count["伸缩主机"] != 1 || count["关联负载均衡"] != 1 || count["绑定安全组"] != map[string]int{"baidu": 10, "volcengine": 6}[p] {
			t.Fatal(p, count)
		}
		if p == "baidu" && count["后端主机"] != 3 || p == "volcengine" && count["后端网卡"] != 1 {
			t.Fatal(p, count)
		}
	}
}

func TestTags(t *testing.T) {
	for _, test := range []struct{ api, field, k, v string }{{"blist", "tags", "tagKey", "tagValue"}, {"vlist", "Tags", "Key", "Value"}} {
		read := func(tags any) *Asset { return item(vm, "", "").read(test.api, M{test.field: tags}) }
		for _, raw := range []any{nil, "bad", []any{M{test.k: "x"}}, []any{M{test.k: "x", test.v: "1"}, M{test.k: "x", test.v: "2"}}} {
			if read(raw).Fields["tags"] != nil {
				t.Fatal("unknown tag set")
			}
		}
		if !reflect.DeepEqual(read([]any{}).Fields["tags"], M{}) {
			t.Fatal("empty tag set")
		}
		if !reflect.DeepEqual(read([]any{M{test.k: "owner", test.v: ""}}).Fields["tags"], M{"owner": ""}) {
			t.Fatal("empty tag value")
		}
	}
}
