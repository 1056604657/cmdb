package main

import (
	"errors"
	"github.com/1056604657/cmdb/backend/collector"
	"testing"
)

// Exercise the provider parser and the same graph builder used by publication.
func scenario(t *testing.T, provider string, change func(string, M)) ([]Resource, map[Edge]bool) {
	t.Helper()
	f := collector.Replay(provider)
	items, _, err := collector.Collect(provider, func(s string, p M) (M, error) {
		m, e := f(s, p)
		if e == nil {
			change(s, m)
		}
		return m, e
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows []Resource
	edges := map[Edge]bool{}
	for id, a := range items {
		r := Resource{ID: id, Native: a.ID(), Name: a.ID(), Kind: a.Kind, Product: a.Product, Fields: a.Fields, Sources: a.Sources}
		for _, l := range a.Links {
			if items[l.Target] != nil && l.Reason == "" {
				edges[Edge{0, id, l.Target, l.Relation}] = true
			} else {
				r.Unresolved = append(r.Unresolved, l)
			}
		}
		rows = append(rows, r)
	}
	buildPaths(rows, edges)
	return rows, edges
}
func TestPolicyPorts(t *testing.T) {
	rows, _ := scenario(t, "baidu", func(s string, m M) {
		switch s {
		case "bpolicy":
			rules := m["policyList"].([]any)
			other := M{"appServerGroupId": "group-1", "groupType": "Server", "id": "policy-3", "backendPort": 9443.0}
			rules[0].(M)["backendPort"] = 8443.0
			m["policyList"] = append(rules[:1], other)
		case "bmembers", "bmember":
			for i, p := range m["backendServerList"].([]any)[0].(M)["portList"].([]any) {
				v := p.(M)
				v["policyId"] = []string{"policy-1", "policy-3"}[i]
				v["listenerPort"] = 443.0
			}
		}
	})
	seen := 0
	for _, r := range rows {
		if r.Kind != "lb.rule" {
			continue
		}
		for _, p := range r.Paths {
			if p.Title == "负载转发" {
				for _, v := range p.Steps {
					if v.Kind == "lb.member" {
						seen++
						if v.Name != "i-demo-01-"+txt(r.Fields["backend_port"]) {
							t.Errorf("cross-wired %s -> %s", r.Native, v.Name)
						}
					}
				}
			}
		}
	}
	if seen != 2 {
		t.Errorf("expected exactly 2 targets, got %d", seen)
	}
}
func TestProviderRelations(t *testing.T) {
	for _, c := range []struct{ typ, id, kind string }{{"ClbInstance", "lb-web", "lb.instance"}, {"EcsInstance", "i-demo-01", "compute.instance"}, {"NetworkInterface", "eni-2", "net.eni"}, {"AlbInstance", "va-lb", "lb.instance"}} {
		rows, edges := scenario(t, "volcengine", func(s string, m M) {
			if s == "veip" {
				v := m["Result"].(M)["EipAddresses"].([]any)[0].(M)
				v["InstanceType"] = c.typ
				v["InstanceId"] = c.id
			}
		})
		var a, b string
		for _, r := range rows {
			if r.Kind == "net.eip" {
				a = r.ID
			}
			if r.Kind == c.kind && r.Native == c.id {
				b = r.ID
			}
		}
		if !edges[Edge{0, a, b, "绑定对象"}] {
			t.Error("missing EIP binding", c)
		}
	}
	rows, _ := scenario(t, "baidu", func(s string, m M) {
		if s == "bsgd" {
			r := m["rules"].([]any)[1].(M)
			delete(r, "destIp")
			r["destGroupId"] = "sg-other"
		}
	})
	for _, r := range rows {
		if r.Native == "rule-out" && (r.Fields["destination_group"] != "sg-other" || len(r.Unresolved) != 1) {
			t.Error("destination lost")
		}
	}
	for _, redirect := range []bool{true, false} {
		rows, _ := scenario(t, "volcengine", func(s string, m M) {
			if s == "varules" {
				r := m["Result"].(M)["Rules"].([]any)[0].(M)
				if redirect {
					r["RuleAction"] = "Redirect"
					return
				}
				delete(r, "ServerGroupId")
				r["RuleActions"] = []any{M{"Type": "ForwardGroup", "ForwardGroupConfig": M{"ServerGroupTuples": []any{M{"ServerGroupId": "va-group", "Weight": 75.0}, M{"ServerGroupId": "other", "Weight": 25.0}}}}}
			}
		})
		for _, r := range rows {
			if r.Native == "a-rule" {
				if len(r.Paths) != 1 || (r.Paths[0].Title == "负载转发") == redirect {
					t.Error("ALB action incorrectly mapped", redirect)
				}
				if !redirect && (len(r.Unresolved) != 1 || txt(r.Fields["group_weights"]) != "[75 25]") {
					t.Error("lost ALB group weights")
				}
			}
		}
	}
}
func TestSeparatePathPages(t *testing.T) {
	hosts := []Resource{{ID: "vm", Name: "host", Kind: "compute.instance"}, {ID: "eni", Name: "nic", Kind: "net.eni"}, {ID: "sg", Name: "sg", Kind: "policy.group"}, {ID: "d", Name: "z-volume", Kind: "storage.disk"}}
	links := map[Edge]bool{{0, "eni", "vm", "挂载主机"}: true, {0, "eni", "sg", "绑定安全组"}: true, {0, "d", "vm", "挂载主机"}: true}
	for i := 0; i < 80; i++ {
		id := "r-" + txt(i)
		hosts = append(hosts, Resource{ID: id, Name: id, Kind: "policy.rule"})
		links[Edge{0, id, "sg", "所属安全组"}] = true
	}
	pages := buildPaths(hosts, links)
	h := hosts[0]
	if h.PathCounts["存储依赖"] != 1 || h.PathCounts["安全策略"] != 80 {
		t.Fatal(h.PathCounts)
	}
	var records []Path
	for _, p := range h.Paths {
		if p.Title == "安全策略" {
			records = append(records, p)
		}
	}
	if len(records) != pathSize {
		t.Fatal("missing first page")
	}
	for _, p := range pages {
		if p.Resource == h.ID && p.Title == "安全策略" {
			if p.Offset != len(records) {
				t.Fatal("missing page")
			}
			records = append(records, p.Items...)
		}
	}
	ids := map[string]bool{}
	for _, p := range records {
		ids[p.Steps[len(p.Steps)-1].ID] = true
	}
	if len(ids) != 80 {
		t.Fatal("missing security rules")
	}
}
func TestSourceRouteEvidence(t *testing.T) {
	for _, cidr := range []string{"10.20.1.0/24", "10.30.1.0/24", ""} {
		rows, _ := scenario(t, "baidu", func(s string, m M) {
			if s == "broute" {
				m["routeRules"].([]any)[0].(M)["sourceAddress"] = cidr
			}
		})
		for _, r := range rows {
			if r.Kind == "compute.instance" {
				if (r.PathCounts["路由候选"] == 1) != (cidr == "10.20.1.0/24") || r.PathCounts["路由配置"] > 0 {
					t.Fatalf("invalid route evidence %s %v", cidr, r.PathCounts)
				}
				if r.PathCounts["子网策略"] != 1 {
					t.Fatal("missing subnet ACL")
				}
			}
		}
	}
}

func TestManagedCandidates(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		rows, _ := scenario(t, provider, func(string, M) {})
		records := 0
		for _, r := range rows {
			if r.Kind == "dns.record" {
				records++
				if r.PathCounts["解析候选"] != 1 {
					t.Fatal(provider, r.Name, r.Fields, r.PathCounts)
				}
				for _, p := range r.Paths {
					if p.Title == "解析候选" && (!p.Steps[2].Inferred || len(p.Steps) != 4) {
						t.Fatal(p)
					}
				}
			}
		}
		if records != 3 {
			t.Fatal(records)
		}
	}
}

func TestDNSCandidateBoundary(t *testing.T) {
	for _, tc := range []struct {
		state        bool
		kind         string
		scope, batch uint
		want         int
	}{
		{true, "CNAME", 1, 1, 0}, {false, "A", 1, 1, 0}, {true, "A", 1, 1, 0}, {true, "A", 2, 1, 1}, {true, "A", 1, 2, 1},
	} {
		rows := []Resource{{ID: "z", Scope: 1, Batch: 1, Kind: "dns.zone"}, {ID: "r", Scope: 1, Batch: 1, Kind: "dns.record", Fields: M{"target": "192.0.2.1", "state": tc.state, "record_type": tc.kind}}, {ID: "a", Scope: 1, Batch: 1, Kind: "net.eip", Fields: M{"address": "192.0.2.1"}}, {ID: "b", Scope: tc.scope, Batch: tc.batch, Kind: "net.eip", Fields: M{"address": "192.0.2.1"}}}
		if !tc.state || tc.kind == "CNAME" {
			rows[3].Missing = 1
		}
		buildPaths(rows, map[Edge]bool{{1, "r", "z", "所属域名"}: true})
		if rows[1].PathCounts["解析候选"] != tc.want || rows[1].PathCounts["域名记录"] != 1 {
			t.Fatal(tc)
		}
	}
}

func TestConflictingOwnership(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		rows, edges := scenario(t, provider, func(op string, d M) {
			switch op {
			case "benid":
				if d["eniId"] == "eni-1" {
					d["instanceId"] = "i-demo-02"
				}
			case "venil":
				for _, v := range d["Result"].(M)["NetworkInterfaceSets"].([]any) {
					x := v.(M)
					if x["NetworkInterfaceId"] == "eni-1" {
						x["Attachment"].(M)["InstanceId"] = "i-demo-02"
					}
				}
			}
		})
		found := false
		for _, r := range rows {
			if r.Native != "eni-1" {
				continue
			}
			for _, l := range r.Unresolved {
				if l.Relation == "挂载主机" && l.Reason != "" {
					found = true
				}
			}
			for e := range edges {
				if e.Src == r.ID && e.Relation == "挂载主机" || e.Dst == r.ID && e.Relation == "挂载网卡" {
					t.Fatal(provider, e)
				}
			}
		}
		if !found {
			t.Fatal("no conflict reported", provider)
		}
	}
}

func TestClassicAndVPNPaths(t *testing.T) {
	rows, _ := scenario(t, "baidu", func(string, M) {})
	seen := map[string]bool{}
	for _, r := range rows {
		for _, p := range r.Paths {
			if r.Product == "Classic BLB" && r.Kind == "lb.instance" && p.Title == "负载转发" && p.Steps[len(p.Steps)-1].Kind == "compute.instance" {
				seen["classic"] = true
			}
			if r.Kind == "net.vpn" && p.Title == "网络归属" && p.Steps[len(p.Steps)-1].Kind == "net.vpc" {
				seen["vpn"] = true
			}
		}
	}
	if len(seen) != 2 {
		t.Fatal(seen)
	}
}

func TestRetainedEvidence(t *testing.T) {
	host := Resource{Native: "i", Fields: M{"volume_refs": []any{"v"}}, Sources: map[string]M{"volume_refs": {"retained": true}}}
	disk := Resource{Native: "v", Fields: M{"instance_ref": "i"}}
	if evidenceFor(disk, host, "挂载主机").Basis == "两端一致" {
		t.Fatal("stale fields corroborated")
	}
}

func TestCrossVPCMembershipIsNotPublished(t *testing.T) {
	rows, edges := scenario(t, "baidu", func(op string, d M) {
		if op == "bdetail" {
			d["instance"].(M)["vpcId"] = "other"
		}
	})
	checked := 0
	for _, r := range rows {
		if r.Kind != "compute.instance" {
			continue
		}
		for e := range edges {
			if e.Src == r.ID && e.Relation == "所属子网" {
				t.Fatal(e)
			}
		}
		for _, l := range r.Unresolved {
			if l.Relation == "所属子网" && l.Reason != "" {
				checked++
			}
		}
	}
	if checked != 6 {
		t.Fatal(checked)
	}
}

func TestExtendedRelations(t *testing.T) {
	for _, tc := range []struct {
		p, region string
		want      map[string]int
	}{
		{"baidu", "bj", map[string]int{"所属防火墙": 1, "绑定防火墙": 1, "边界实例": 1, "所属专线": 1, "使用证书": 2}},
		{"volcengine", "cn-beijing", map[string]int{"所属云企业网": 1, "接入私有网络": 1, "防护负载均衡": 1, "保护网关": 1, "回源存储桶": 1, "接入专线网关": 1}},
	} {
		items, _, e := collector.CollectRegion(tc.p, tc.region, collector.Replay(tc.p), collector.DemoProducts)
		if e != nil {
			t.Fatal(e)
		}
		for _, a := range items {
			for _, l := range a.Links {
				if _, ok := tc.want[l.Relation]; ok {
					if l.Reason != "" || items[l.Target] == nil {
						t.Fatal(l)
					}
					tc.want[l.Relation]--
				}
			}
		}
		for k, n := range tc.want {
			if n != 0 {
				t.Fatal(k, n)
			}
		}
	}
}

func TestEmbeddedPrimaryWithoutImageOrENI(t *testing.T) {
	rows, _ := scenario(t, "baidu", func(op string, m M) {
		switch op {
		case "benil":
			m["enis"] = []any{}
		case "bimg":
			m["images"] = []any{}
		case "bdetail":
			h := m["instance"].(M)
			n := h["nicInfo"].(M)
			n["ips"] = []any{M{"privateIp": h["internalIp"], "primary": "true"}}
			n["subnetId"] = h["subnetId"]
			n["vpcId"] = h["vpcId"]
			n["securityGroups"] = []any{"sg-web"}
			for _, k := range []string{"internalIp", "subnetId", "vpcId"} {
				delete(h, k)
			}
		case "broute":
			m["routeRules"].([]any)[0].(M)["sourceAddress"] = "10.20.1.0/24"
		}
	})
	for _, r := range rows {
		if r.Kind != "compute.instance" || r.Native != "i-demo-01" {
			continue
		}
		if len(r.Unresolved) > 0 || r.Fields["image_ref"] != "img-ubuntu" || r.Fields["private_ip"] != "10.20.1.11" {
			t.Fatal(r.Unresolved, r.Fields)
		}
		for _, title := range []string{"网络归属", "安全策略", "子网策略", "路由候选", "DNAT 候选", "SNAT 候选"} {
			if r.PathCounts[title] == 0 {
				t.Fatal(title, r.PathCounts)
			}
		}
		for _, p := range r.Paths {
			for _, s := range p.Steps {
				if s.Kind == "net.eni" || s.Kind == "image.machine" {
					t.Fatal(p)
				}
			}
		}
		return
	}
	t.Fatal("host missing")
}

func TestOptionalHostAPIFailure(t *testing.T) {
	replay := collector.Replay("baidu")
	items, _, report, err := collector.CollectAll("baidu", "bj", func(op string, m M) (M, error) {
		if op == "beni" || op == "bimg" {
			return nil, errors.New("unavailable")
		}
		return replay(op, m)
	}, true)
	if err != nil || report["BCC"].Count != 6 || report["bcc_interfaces"].Status != "failed" || report["image.machine"].Status != "failed" || report["ENI"].Count != 6 {
		t.Fatal(err, report)
	}
	for _, a := range items {
		if a.Kind == "compute.instance" && a.Fields["image_ref"] == nil {
			t.Fatal("image id lost")
		}
	}
}

func TestSecondarySubnetNotHostPlacement(t *testing.T) {
	rows, _ := scenario(t, "volcengine", func(op string, m M) {
		if op != "vlist" {
			return
		}
		h := m["Result"].(M)["Instances"].([]any)[0].(M)
		n := h["NetworkInterfaces"].([]any)[0].(M)
		n["Type"] = "Primary"
		h["NetworkInterfaces"] = []any{M{"Type": "Secondary", "NetworkInterfaceId": "eni-extra", "SubnetId": "subnet-extra", "PrimaryIpAddress": "10.20.2.22"}, n}
	})
	for _, r := range rows {
		if r.Fields["primary_eni"] == "eni-1" {
			if fresh(&r, "subnet_ref") != "subnet-app" || fresh(&r, "private_ip") != "10.20.1.11" || fresh(&r, "eni_refs") != "eni-extra eni-1" {
				t.Fatal(r.Fields)
			}
			return
		}
	}
	t.Fatal("primary interface not recognized")
}

func TestInstanceOnlyAttachment(t *testing.T) {
	rows := []Resource{{ID: "host", Kind: "compute.instance"}, {ID: "secondary", Kind: "net.eni"}, {ID: "sub", Kind: "net.subnet"}}
	edges := map[Edge]bool{{0, "host", "secondary", "挂载网卡"}: true, {0, "secondary", "sub", "所属子网"}: true}
	buildPaths(rows, edges)
	for _, p := range rows[0].Paths {
		if p.Title == "网络归属" && len(p.Steps) == 3 && p.Steps[1].ID == "secondary" && p.Steps[2].ID == "sub" && len(edges) == 2 {
			return
		}
	}
	t.Fatal(rows[0].Paths)
}
