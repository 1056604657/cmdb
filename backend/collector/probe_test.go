package collector

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCredentialProbeUsesIndependentLists(t *testing.T) {
	for _, provider := range []string{"baidu", "volcengine"} {
		w := Worker{Provider: provider, Region: "bj", Access: "test", Secret: "test"}
		for _, denials := range []int{0, 1, 2, 3} {
			calls := 0
			label := w.probe(context.Background(), storageTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				code := 200
				body := `{"instances":[],"vpcs":[],"eipList":[]}`
				if provider == "volcengine" {
					body = `{"Result":{"Instances":[],"Vpcs":[],"EipAddresses":[]}}`
				}
				if calls <= denials {
					code = 403
					body = "PRIVATE"
				}
				return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
			}))
			if calls != min(3, denials+1) || (label != "") != (denials < 3) {
				t.Fatal(provider, calls, label)
			}
		}
	}
}

func TestSafeRetryLog(t *testing.T) {
	w := Worker{Provider: "baidu", Region: "bj", Access: "test", Secret: "test"}
	events := []string{}
	_, err := w.readHTTP(context.Background(), "blist", M{}, storageTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("PRIVATE")), Request: req, Header: http.Header{"Retry-After": []string{"2"}}}, nil
	}), func(time.Duration) {}, 3, func(message string) { events = append(events, message) })
	if err == nil || len(events) != 2 || !strings.Contains(events[0], "限流") || !strings.Contains(events[0], "2s") || strings.Contains(strings.Join(events, ""), "PRIVATE") {
		t.Fatal(events, err)
	}
}
