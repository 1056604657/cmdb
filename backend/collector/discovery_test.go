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
