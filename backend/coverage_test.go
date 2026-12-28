package main

import (
	"github.com/1056604657/cmdb/backend/collector"
	"testing"
)

func TestCoverageKinds(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		a, _, err := collector.Collect(p, collector.Replay(p))
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range a {
			if len(required[x.Kind]) == 0 {
				t.Error(x.Kind)
			}
		}
	}
	r := Resource{Kind: "lb.member", Fields: M{"weight": 0, "address": "10.0.0.1"}}
	if len(gaps(r)) != 0 {
		t.Fatal(gaps(r))
	}
	delete(r.Fields, "address")
	if len(gaps(r)) != 1 {
		t.Fatal(gaps(r))
	}
}
