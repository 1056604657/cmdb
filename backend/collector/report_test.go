package collector

import (
	"errors"
	"testing"
)

func TestEveryOperationFailure(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		replay := Replay(p)
		all, counts, report, err := CollectAll(p, "", replay, true)
		if err != nil {
			t.Fatal(err)
		}
		for group, v := range report {
			if v.Status != "ok" {
				t.Fatal(group, v)
			}
		}
		for _, a := range all {
			if report[Group(a.Product, a.Kind)].Count < 1 {
				t.Fatal(a.Product, a.Kind)
			}
		}
		// Inject a failure at every exercised operation, including detail pages.
		for op := range counts {
			rows, _, results, err := CollectAll(p, "", func(k string, args M) (M, error) {
				if k == op {
					return nil, errors.New("PRIVATE")
				}
				return replay(k, args)
			}, true)
			if err != nil || len(rows) == 0 {
				t.Fatal(op, err)
			}
			failed := false
			for _, v := range results {
				if v.Status == "failed" {
					failed = true
					if v.Reason == "PRIVATE" {
						t.Fatal("unsafe reason")
					}
				}
			}
			if !failed {
				t.Fatal("silent failure", op)
			}
			for key, a := range all {
				if (rows[key] == nil) != results.Held(a.Product, a.Kind) {
					t.Fatal("incorrect quarantine", op, a.Kind, a.Product)
				}
			}
		}
		_, regional, results, err := CollectAll(p, "", replay, false)
		if err != nil || results["object"].Status != "home" {
			t.Fatal(results)
		}
		for op := range regional {
			if Global(p, Ops[op].Product) {
				t.Fatal("duplicate global query", op)
			}
		}
	}
}
