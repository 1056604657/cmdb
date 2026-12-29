package collector

import "testing"

func TestDiscoveryAndVPN(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		f := Replay(p)
		a, c, e := CollectSelected(p, func(op string, m M) (M, error) {
			if op == p[:1]+"regions" {
				return nil, invalid("认证或授权失败")
			}
			if op == "bvpn" && m["vpcId"] != "vpc-core" {
				t.Fatal(m)
			}
			return f(op, m)
		}, "vpn")
		if e != nil || c[p[:1]+"regions"]["status"] != "denied" {
			t.Fatal(p, e)
		}
		vpn := a[key("net.vpn", "", "vpn-01")]
		if vpn == nil || len(vpn.Links) != 1 || vpn.Links[0].Target != key("net.vpc", "", "vpc-core") {
			t.Fatal(vpn)
		}
		w := Worker{p, "bj", "dummy", "dummy", ""}
		req, e := w.request(p[:1]+"vpn", M{})
		if e != nil || req.Method != "GET" {
			t.Fatal(p, e)
		}
		req, e = w.request(p[:1]+"regions", M{})
		if e != nil || p == "baidu" && (req.Method != "POST" || req.ContentLength != 2 || req.URL.Path != "/v2/region/describeRegions") {
			t.Fatal(p, e)
		}
	}
}

func TestChangingTokenTotalCannotPublish(t *testing.T) {
	f := Replay("volcengine")
	for _, last := range []any{nil, 2.0} {
		items, counts, err := CollectSelected("volcengine", func(op string, p M) (M, error) {
			if op != "vlist" {
				return f(op, p)
			}
			result := M{"Instances": []any{M{}}}
			if p["NextToken"] == nil {
				result["NextToken"] = "second"
				result["TotalCount"] = 3.0
			} else {
				result["TotalCount"] = last
			}
			return M{"Result": result}, nil
		}, "")
		if err == nil || items != nil || counts["vlist"]["status"] != "partial" || counts["vlist"]["pages"] != 2 {
			t.Fatal(err, counts)
		}
	}
}

func TestForeignGatewayNotTrusted(t *testing.T) {
	for _, kind := range []string{"net.vpn", "net.nat"} {
		table := item("net.route_table", "VPC", "")
		table.Fields = M{"native_id": "table", "vpc_ref": "one"}
		gateway := item(kind, "gateway", "")
		gateway.Fields = M{"native_id": "gateway", "vpc_ref": "two"}
		entry := item("net.route", "VPC", table.ID())
		entry.Fields = M{"native_id": "to-gateway"}
		entry.link("下一跳", kind, "", gateway.ID())
		reconcile(map[string]*Asset{table.Key(): table, gateway.Key(): gateway, entry.Key(): entry})
		if entry.Links[0].Reason == "" {
			t.Fatal(kind)
		}
	}
}
