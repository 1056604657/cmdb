package collector

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
)

type storageTransport func(*http.Request) (*http.Response, error)

func (f storageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTOSRequest(t *testing.T) {
	w := Worker{"volcengine", "cn-beijing", "fake-id", "fake-secret", "fake-token"}
	reply := `{"Buckets":[{"Name":"example","Location":"cn-beijing"}]}`
	tr := tos.WithHTTPTransport(storageTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "tos-cn-beijing.volces.com" || r.Method != "GET" || r.Header.Get("Authorization") == "" || r.Header.Get("X-Tos-Security-Token") == "" {
			t.Fatal("incorrect TOS request")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
	}))
	d, err := w.tosBuckets(tr)
	if err != nil || len(d["Buckets"].([]any)) != 1 {
		t.Fatal(err)
	}
	reply = `{}`
	if _, err = w.tosBuckets(tr); err == nil {
		t.Fatal("missing inventory treated as empty")
	}
}

func TestProductIsolation(t *testing.T) {
	for _, p := range []string{"baidu", "volcengine"} {
		reg := map[string]string{"baidu": "bj", "volcengine": "cn-beijing"}[p]
		for _, product := range []string{"object", "cdn", "cert", "waf", "firewall", "dedicated", "interconnect", "kafka", "scaling", "mongo", "files", "logs"} {
			a, c, e := CollectRegion(p, reg, Replay(p), product)
			if e != nil {
				t.Fatal(p, product, e)
			}
			found := false
			for op := range c {
				if q := Ops[op].Product; q != "" && q != product {
					t.Fatal("disabled API called", op)
				}
			}
			for _, x := range a {
				if root := extraInventory[x.Product]; root != "" {
					if Ops[root].Product != product || c[root] == nil {
						t.Fatal(product, x.Product)
					}
					found = true
				}
			}
			if !found {
				t.Fatal("no assets", p, product)
			}
		}
	}
}
func TestExtendedPaginationAndFiltering(t *testing.T) {
	for _, op := range []string{"bwaf", "vwaf", "vcdn", "vkafka"} {
		spec := Ops[op]
		calls := 0
		r := reader{provider: spec.Provider, counts: map[string]M{}, fetch: func(s string, p M) (M, error) {
			calls++
			if p[strings.Split(spec.Paging, "/")[0]] != calls {
				t.Fatal(op, p)
			}
			switch op {
			case "bwaf":
				return M{"success": true, "result": M{"tableCount": 2.0, "result": []any{M{}}}}, nil
			case "vwaf":
				return M{"Result": M{"TotalCount": 2.0, "CurrentPage": float64(calls), "Data": []any{M{}}}}, nil
			case "vcdn":
				return M{"Result": M{"Total": 2.0, "PageNum": float64(calls), "Data": []any{M{}}}}, nil
			default:
				return M{"Result": M{"Total": 2.0, "InstancesInfo": []any{M{}}}}, nil
			}
		}}
		if len(r.rows(op)) != 2 || calls != 2 {
			t.Fatal(op)
		}
	}
	f := Replay("baidu")
	a, _, err := CollectRegion("baidu", "bj", func(op string, p M) (M, error) {
		d, err := f(op, p)
		switch op {
		case "bchannel":
			d["etChannels"].([]any)[0].(M)["bgpKey"] = "PRIVATE_VALUE"
		case "bcdninfo":
			d["https"].(M)["key"] = "PRIVATE_VALUE"
			d["origin"] = []any{M{"peer": "https://host/?token=PRIVATE_VALUE"}}
		case "bcert":
			d["certs"].([]any)[0].(M)["certPrivateData"] = "PRIVATE_VALUE"
		}
		return d, err
	}, "dedicated,cert,cdn")
	buf, _ := json.Marshal(a)
	if err != nil || strings.Contains(string(buf), "PRIVATE_VALUE") {
		t.Fatal("unexpected payload", err)
	}
}
func TestExtendedFailure(t *testing.T) {
	for _, op := range []string{"bcdninfo", "bkafkainfo", "bcfwinfo", "bwaf", "vcdninfo", "vkafkainfo", "vnatfw"} {
		spec := Ops[op]
		f := Replay(spec.Provider)
		a, c, e := CollectSelected(spec.Provider, func(s string, m M) (M, error) {
			if op == s {
				return nil, invalid("认证或授权失败")
			}
			return f(s, m)
		}, spec.Product)
		if a != nil || e == nil || c[op]["status"] != "denied" {
			t.Fatal(op, e)
		}
	}
}

func TestProductRequests(t *testing.T) {
	for _, tc := range []struct {
		op, method, host, path string
		params                 M
	}{
		{"basinfo", "GET", "as.bj.baidubce.com", "/v1/group/detail/as-1", M{"groupId": "as-1"}},
		{"bmongoinfo", "GET", "mongodb.bj.baidubce.com", "/v1/instance/m-1", M{"instanceId": "m-1"}},
		{"vasnodes", "GET", "open.volcengineapi.com", "/", M{"ScalingGroupId": "as-1"}},
		{"vmongoinfo", "POST", "open.volcengineapi.com", "/", M{"InstanceId": "m-1"}},
		{"bwaf", "POST", "waf.bj.baidubce.com", "/v1/waf/domain/list", M{"pageNo": 1, "pageSize": 50}},
		{"bbuckets", "GET", "bj.bcebos.com", "/", nil},
		{"bcdninfo", "GET", "cdn.baidubce.com", "/v2/domain/images.example.com/config", M{"domain": "images.example.com"}},
		{"bchannel", "GET", "bcc.bj.baidubce.com", "/v1/et/dc-01/channel", M{"etId": "dc-01"}},
		{"vdc", "GET", "open.volcengineapi.com", "/", M{"PageNumber": 1}},
		{"vnatfw", "POST", "open.volcengineapi.com", "/", M{"RegionCode": []string{"cn-beijing"}}},
	} {
		op := Ops[tc.op]
		r := "bj"
		if op.Provider == "volcengine" {
			r = "cn-beijing"
		}
		w := Worker{op.Provider, r, "dummy", "dummy", ""}
		req, e := w.request(tc.op, clone(tc.params))
		if e != nil || req.Method != tc.method || req.URL.Host != tc.host || req.URL.Path != tc.path || req.Header.Get("Authorization") == "" {
			t.Fatal(tc.op, e)
		}
		if req.Method == "POST" {
			body, _ := io.ReadAll(req.Body)
			expected, _ := json.Marshal(tc.params)
			if string(body) != string(expected) {
				t.Fatal(tc.op)
			}
		}
	}
}
