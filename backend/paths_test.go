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

func TestPrimaryIDAndNetworkContext(t *testing.T) {
	rows, _ := scenario(t, "baidu", func(op string, m M) {
		switch op {
		case "benil":
			m["enis"] = []any{}
		case "bdetail":
			info := m["instance"].(M)["nicInfo"].(M)
			info["enterpriseSecurityGroups"] = []any{"esg-1"}
		case "beip":
			m["eipList"] = append(m["eipList"].([]any), M{"eip": "192.0.2.21", "eipId": "e2", "instanceType": "ENI", "instanceId": "eni-1"})
		case "bip":
			m["memberList"].([]any)[0].(M)["ip"] = "10.20.1.11"
		}
	})
	for _, host := range rows {
		if host.Native != "i-demo-01" || host.Kind != "compute.instance" {
			continue
		}
		found := map[string]bool{}
		for _, p := range host.Paths {
			for _, s := range p.Steps {
				found[p.Title+s.Kind] = true
			}
		}
		for _, want := range []string{"公网绑定net.eip", "安全策略policy.enterprise", "负载转发候选lb.ip_member", "周边网络lb.group", "周边网络policy.enterprise"} {
			if !found[want] {
				t.Errorf("missing %s in %v", want, found)
			}
		}
		return
	}
	t.Fatal("missing host")
}
func TestMissingVPCInventoryIsNotGlobal(t *testing.T) {
	rows := []Resource{
		{ID: "vm", Kind: "compute.instance", Fields: M{"vpc_ref": "v", "private_ip": "10.0.0.1"}},
		{ID: "nat", Kind: "net.nat", Fields: M{"vpc_ref": "v"}},
		{ID: "rule", Kind: "net.dnat", Fields: M{"private_ip": "10.0.0.1"}},
		{ID: "snat", Kind: "net.snat", Fields: M{"source": "10.0.0.1"}},
	}
	edges := map[Edge]bool{{0, "rule", "nat", "所属网关"}: true, {0, "snat", "nat", "所属网关"}: true}
	check := func(want int) {
		t.Helper()
		buildPaths(rows, edges)
		for _, title := range []string{"SNAT 候选", "DNAT 候选"} {
			if rows[0].PathCounts[title] != want {
				t.Fatal(rows[0].Paths, want)
			}
		}
	}
	check(1)
	rows[0].Scope = 2
	check(0)
	rows[0].Scope = 0
	rows[0].Batch = 1
	check(0)
	rows[0].Batch = 0
	rows[0].Fields["vpc_ref"] = "other"
	check(0)
	rows[0].Fields["vpc_ref"] = "v"
	rows[0].Paused = true
	check(0)
	rows[0].Paused = false
	rows[0].Sources = map[string]M{"vpc_ref": {"retained": true}}
	check(0)
}

func TestReverseEIPOnlyWithoutConflictingTarget(t *testing.T) {
	rows := []Resource{{ID: "ip", Kind: "net.eip", Fields: M{}}, {ID: "nic", Kind: "net.eni"}, {ID: "host", Kind: "compute.instance"}}
	edges := map[Edge]bool{{0, "nic", "host", "挂载主机"}: true, {0, "nic", "ip", "关联网卡公网地址"}: true}
	buildPaths(rows, edges)
	if rows[2].PathCounts["公网绑定"] != 1 {
		t.Fatal(rows[2].Paths)
	}
	rows[0].Fields["attached_id"] = "elsewhere"
	buildPaths(rows, edges)
	if rows[2].PathCounts["公网绑定"] != 0 {
		t.Fatal(rows[2].Paths)
	}
}
func TestNoGuessForAmbiguousPrimaryNIC(t *testing.T) {
	rows, _ := scenario(t, "baidu", func(op string, m M) {
		switch op {
		case "benil":
			m["enis"] = []any{}
		case "bdetail":
			m["instance"].(M)["nicInfo"].(M)["eniId"] = "ambiguous"
		case "beip":
			m["eipList"] = []any{M{"eip": "192.0.2.21", "eipId": "e2", "instanceType": "ENI", "instanceId": "ambiguous"}}
		}
	})
	for _, host := range rows {
		if host.Kind == "compute.instance" && host.PathCounts["公网绑定"] != 0 {
			t.Fatal(host.Paths)
		}
	}
}

func TestENIPrimaryAddressOnly(t *testing.T) {
	rows := []Resource{
		{ID: "host", Kind: "compute.instance"},
		{ID: "nic", Kind: "net.eni", Fields: M{"vpc_ref": "v", "primary_ip": "10.1.1.10"}},
		{ID: "nat", Kind: "net.nat", Fields: M{"vpc_ref": "v"}},
		{ID: "rule", Kind: "net.dnat", Fields: M{"private_ip": "10.1.1.10"}},
	}
	edges := map[Edge]bool{{0, "nic", "host", "挂载主机"}: true, {0, "rule", "nat", "所属网关"}: true}
	buildPaths(rows, edges)
	if rows[0].PathCounts["DNAT 候选"] != 1 {
		t.Fatal(rows[0].Paths)
	}
	rows[1].Sources = map[string]M{"primary_ip": {"retained": true}}
	buildPaths(rows, edges)
	if rows[0].PathCounts["DNAT 候选"] != 0 {
		t.Fatal(rows[0].Paths)
	}
}
