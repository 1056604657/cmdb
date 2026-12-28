package collector

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOptional(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		_, counts, e := CollectSelected(provider, Replay(provider), "")
		if e != nil || len(counts) != 44 {
			t.Fatal(provider, e, len(counts))
		}
		if _, _, e = CollectSelected(provider, Replay(provider), "typo"); e == nil {
			t.Fatal("silent unknown product")
		}
	}
	f := Replay("baidu")
	a, _, e := CollectSelected("baidu", func(op string, p M) (M, error) {
		x, e := f(op, p)
		if op == "brecords" {
			r := x["records"].([]any)[0].(M)
			r["type"] = "TXT"
			r["value"] = "private-proof-value"
		}
		return x, e
	}, "dns")
	b, _ := json.Marshal(a)
	if e != nil || strings.Contains(string(b), "private-proof-value") {
		t.Fatal("unsafe TXT handling", e)
	}
	w := Worker{"baidu", "bj", "local", "local", ""}
	if _, err := w.request("brecords", M{"zoneName": "example.com/invalid"}); err == nil {
		t.Fatal("invalid zone")
	}
	f = Replay("volcengine")
	_, _, e = CollectSelected("volcengine", func(op string, p M) (M, error) {
		x, e := f(op, p)
		if op == "vrdsdetail" {
			x["Result"].(M)["BasicInfo"].(M)["InstanceId"] = "wrong"
		}
		return x, e
	}, "rds")
	if e == nil {
		t.Fatal("accepted mismatched instance")
	}
}
