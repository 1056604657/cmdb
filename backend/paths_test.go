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

func TestDNATRequiresUniqueCurrentNIC(t *testing.T) {
	rows := []Resource{
		{ID: "vpc", Kind: "net.vpc"},
		{ID: "nat", Kind: "net.nat"},
		{ID: "rule", Kind: "net.dnat", Fields: M{"private_ip": "10.0.0.9"}},
		{ID: "vm", Kind: "compute.instance"},
		{ID: "nic", Kind: "net.eni", Fields: M{"private_ip": []any{"10.0.0.9"}}},
		{ID: "duplicate", Kind: "net.eni", Fields: M{"private_ip": []any{"10.0.0.9"}}},
	}
	edges := map[Edge]bool{{0, "nat", "vpc", "所属网络"}: true, {0, "rule", "nat", "所属网关"}: true, {0, "nic", "vpc", "所属网络"}: true, {0, "duplicate", "vpc", "所属网络"}: true, {0, "nic", "vm", "挂载主机"}: true}
	check := func(want bool) {
		t.Helper()
		buildPaths(rows, edges)
		found := false
		for _, p := range rows[3].Paths {
			if p.Title == "DNAT 候选" {
				found = true
			}
		}
		if found != want {
			t.Fatalf("DNAT candidate %v, want %v", found, want)
		}
	}
	check(false)
	delete(edges, Edge{0, "duplicate", "vpc", "所属网络"})
	check(true)
	rows[4].Sources = map[string]M{"private_ip": {"retained": true}}
	check(false)
}
