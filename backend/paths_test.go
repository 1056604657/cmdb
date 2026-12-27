package main

import "testing"

func TestPathIsolation(t *testing.T) {
	for _, b := range []Resource{{ID: "b", Kind: "net.subnet", Scope: 2, Batch: 1}, {ID: "b", Kind: "net.subnet", Scope: 1, Batch: 2}, {ID: "b", Kind: "net.subnet", Scope: 1, Batch: 1, Missing: 1}} {
		rows := []Resource{{ID: "a", Kind: "compute.instance", Scope: 1, Batch: 1}, b}
		buildPaths(rows, map[Edge]bool{{1, "a", "b", "所属子网"}: true})
		if len(rows[0].Paths) > 0 {
			t.Fatal("stale or foreign path")
		}
	}
}
