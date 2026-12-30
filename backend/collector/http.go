package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/baidubce/bce-sdk-go/auth"
	bce "github.com/baidubce/bce-sdk-go/http"
	"github.com/volcengine/volc-sdk-golang/base"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ErrResourceAbsent = errors.New("resource not found")

type Worker struct{ Provider, Region, Access, Secret, Token string }

var region = regexp.MustCompile("^[a-z0-9-]{1,40}$")
var arg = regexp.MustCompile(`\{(\w+)\}`)
var functionName = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,255}$")
var safe = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

func (w Worker) request(source string, p M) (*http.Request, error) {
	op := Ops[source]
	bad := fmt.Errorf("invalid operation")
	if !region.MatchString(w.Region) || op.Provider != w.Provider || w.Access == "" || w.Secret == "" {
		return nil, bad
	}
	q := url.Values{}
	if op.Provider == "baidu" {
		prefix := map[string]string{"CFS": "cfs", "CFC": "cfc", "BLS": "bls-log", "AS": "as", "MongoDB": "mongodb", "BOS": "bos", "Kafka": "kafka", "ET": "bcc", "CERT": "certificate", "WAF": "waf", "CFW": "cfw", "CDN": "cdn", "VPN": "bcc", "RDS": "rds", "SCS": "redis", "DNS": "dns", "BCC": "bcc", "VPC": "bcc", "EIP": "eip", "BLB": "blb", "CCE": "cce"}[op.Service]
		if prefix == "" {
			return nil, bad
		}
		host := prefix + "." + w.Region + ".baidubce.com"
		switch op.Service {
		case "DNS", "CFW", "CDN", "CERT":
			host = prefix + ".baidubce.com"
		case "BOS":
			host = w.Region + ".bcebos.com"
		case "WAF":
			switch w.Region {
			case "bj":
			case "su", "fwh", "bd", "cd", "yq", "nj", "hkg":
				host = "bss.wf." + w.Region + ".baidubce.com"
			default:
				return nil, invalid("此地域 WAF 服务地址未核实")
			}
		}
		path, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(op.Operation, "GET "), "POST "), "?")
		for _, m := range arg.FindAllStringSubmatch(path, -1) {
			v := str(p[m[1]])
			if m[1] == "domain" {
				if !validZone(strings.TrimPrefix(v, "*.")) {
					return nil, bad
				}
			} else if m[1] == "functionName" {
				if !functionName.MatchString(v) {
					return nil, bad
				}
			} else if m[1] == "zoneName" {
				if !validZone(v) {
					return nil, bad
				}
			} else if !safe.MatchString(v) {
				return nil, bad
			}
			path = strings.ReplaceAll(path, m[0], v)
			delete(p, m[1])
		}
		var raw bce.Request
		method := "GET"
		var body io.Reader
		if strings.HasPrefix(op.Operation, "POST ") {
			method = "POST"
			payload, err := json.Marshal(p)
			if err != nil {
				return nil, err
			}
			body = bytes.NewReader(payload)
			p = nil
			raw.SetHeader("Content-Type", "application/json")
			raw.SetHeader("Content-Length", strconv.Itoa(len(payload)))
		}
		raw.SetMethod(method)
		raw.SetUri(path)
		raw.SetHeader("Host", host)
		for k, v := range p {
			q.Set(k, str(v))
			raw.SetParam(k, str(v))
		}
		(&auth.BceV1Signer{}).Sign(&raw, &auth.BceCredentials{AccessKeyId: w.Access, SecretAccessKey: w.Secret, SessionToken: w.Token}, &auth.SignOptions{HeadersToSign: auth.DEFAULT_HEADERS_TO_SIGN, ExpireSeconds: 1800})
		req, e := http.NewRequest(method, "https://"+host+path, body)
		if e != nil {
			return nil, e
		}
		req.URL.RawQuery = q.Encode()
		for k, v := range raw.Headers() {
			req.Header.Set(k, v)
		}
		return req, nil
	}
	if op.Service == "TLS" {
		for k, v := range p {
			q.Set(k, str(v))
		}
		req, err := http.NewRequest("GET", "https://tls-"+w.Region+".volces.com/"+op.Operation+"?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-tls-apiversion", op.Version)
		cred := base.Credentials{Service: "TLS", Region: w.Region, AccessKeyID: w.Access, SecretAccessKey: w.Secret, SessionToken: w.Token}
		return cred.Sign(req), nil
	}
	host := strings.ReplaceAll(op.Service, "_", "-") + "." + w.Region + ".volcengineapi.com"
	if op.Service == "storage_ebs" || op.Service == "vpn" || extraProduct(op.Product) || op.Service == "mongodb" || op.Service == "rabbitmq" {
		host = "open.volcengineapi.com"
	}
	if op.Service == "dns" {
		host = "dns.volcengineapi.com"
	}
	q.Set("Action", op.Operation)
	q.Set("Version", op.Version)
	method := "GET"
	var body []byte
	if source == "vdisk" || op.Service == "vke" || (op.Product != "" && op.Service != "autoscaling" && source != "vvpn" && op.Service != "directconnect" && op.Service != "cen") {
		method = "POST"
		body, _ = json.Marshal(p)
	} else {
		for k, v := range p {
			q.Set(k, str(v))
		}
	}
	req, e := http.NewRequest(method, "https://"+host+"/?"+q.Encode(), bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	cred := base.Credentials{Service: op.Service, Region: w.Region, AccessKeyID: w.Access, SecretAccessKey: w.Secret, SessionToken: w.Token}
	return cred.Sign(req), nil
}

// RetryLog receives only fixed reason codes, status numbers and durations.
type RetryLog func(message string)

func (w Worker) WithRetryLog(log RetryLog) Fetch {
	return func(s string, p M) (M, error) {
		if s == "vbuckets" {
			return w.tosBuckets()
		}
		return w.readHTTP(context.Background(), s, p, http.DefaultTransport, time.Sleep, 3, log)
	}
}
func (w Worker) Fetch(s string, p M) (M, error) {
	if s == "vbuckets" {
		return w.tosBuckets()
	}
	return w.fetchHTTP(s, p, http.DefaultTransport, time.Sleep)
}
func (w Worker) fetchHTTP(s string, p M, transport http.RoundTripper, sleep func(time.Duration)) (M, error) {
	return w.readHTTP(context.Background(), s, p, transport, sleep, 3, nil)
}

// Check a small set of independent read-only lists. A product permission
// denial is inconclusive for the account and must not short-circuit the rest.
func (w Worker) Probe(ctx context.Context) string {
	return w.probe(ctx, http.DefaultTransport)
}
func (w Worker) probe(ctx context.Context, transport http.RoundTripper) string {
	ops := []string{"blist", "bvpcs", "beip"}
	args := M{"maxKeys": 1}
	if w.Provider == "volcengine" {
		ops = []string{"vlist", "vvpcs", "veip"}
		args = M{"MaxResults": 10}
	}
	for _, s := range ops {
		if ctx.Err() != nil {
			break
		}
		attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
		d, err := w.readHTTP(attempt, s, args, transport, func(time.Duration) {}, 1, nil)
		cancel()
		if err != nil || d["code"] != nil {
			continue
		}
		if meta, ok := d["ResponseMetadata"].(M); ok && meta["Error"] != nil {
			continue
		}
		root := Ops[s].Root
		if key, rest, nested := strings.Cut(root, "."); nested {
			d, _ = d[key].(M)
			root = rest
		}
		if _, ok := d[root].([]any); ok {
			return Ops[s].Label
		}
	}
	return ""
}
func (w Worker) readHTTP(ctx context.Context, s string, p M, transport http.RoundTripper, sleep func(time.Duration), attempts int, retry RetryLog) (M, error) {
	client := http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	delay := 250 * time.Millisecond
	reason := ""
	for i := 0; i < attempts; i++ {
		if i > 0 && retry != nil {
			retry(fmt.Sprintf("%s · 等待 %s 后进行第 %d/%d 次尝试", reason, delay, i+1, attempts))
		}
		sleep(delay)
		delay = 500 * time.Millisecond << i
		req, e := w.request(s, clone(p))
		if e != nil {
			return nil, e
		}
		resp, e := client.Do(req.WithContext(ctx))
		if e != nil {
			reason = "网络连接异常"
			if errors.Is(e, context.DeadlineExceeded) {
				reason = "接口请求超时"
			}
			continue
		}
		buf, e := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, invalid("认证或授权失败")
		}
		if resp.StatusCode == 429 && i == attempts-1 {
			return nil, invalid("接口限流，重试已耗尽")
		}
		if resp.StatusCode == 429 || resp.StatusCode >= 500 || resp.StatusCode == 408 || (resp.StatusCode == 200 && e != nil) {
			reason = fmt.Sprintf("云端返回 HTTP %d", resp.StatusCode)
			if resp.StatusCode == 429 {
				reason = "接口限流"
			} else if e != nil {
				reason = "响应读取中断"
			}
			// Respect bounded Retry-After hints without holding a worker for an arbitrary period.
			if hint := resp.Header.Get("Retry-After"); hint != "" {
				var wait time.Duration
				if seconds, err := strconv.ParseUint(hint, 10, 32); err == nil {
					wait = time.Duration(seconds) * time.Second
				} else if when, err := http.ParseTime(hint); err == nil {
					wait = time.Until(when)
				}
				if wait > 30*time.Second {
					return nil, invalid("云端要求稍后重试，本次停止请求")
				}
				delay = max(delay, wait)
			}
			continue
		}
		if e == nil && (resp.StatusCode == 404 || resp.StatusCode == 400 || resp.StatusCode == 200) {
			var envelope struct {
				Code             string
				ResponseMetadata struct{ Error struct{ Code string } }
			}
			if json.Unmarshal(buf, &envelope) == nil {
				code := envelope.Code
				if w.Provider == "volcengine" {
					code = envelope.ResponseMetadata.Error.Code
				}
				baseCode, _, _ := strings.Cut(code, ".")
				switch baseCode {
				case "AccessDenied", "Forbidden", "UnauthorizedOperation", "InvalidAccessKeyId", "SignatureDoesNotMatch":
					return nil, invalid("认证或授权失败")
				case "Throttling", "RequestLimitExceeded", "LimitExceededException", "TooManyRequests":
					reason = "接口限流"
					if i == attempts-1 {
						return nil, invalid("接口限流，重试已耗尽")
					}
					continue
				}
				switch code {
				case "ResourceNotFound", "InstanceNotFound", "InvalidInstanceId.NotFound", "InvalidInstance.NotFound", "InvalidVolumeId.NotFound", "InvalidSecurityGroupId.NotFound":
					return nil, ErrResourceAbsent
				}
			}
		}
		if resp.StatusCode != 200 || e != nil || len(buf) >= 32<<20 {
			return nil, fmt.Errorf("upstream status %d", resp.StatusCode)
		}
		var out M
		if e = json.Unmarshal(buf, &out); e != nil || out == nil {
			reason = "响应格式异常"
			continue
		}
		return out, nil
	}
	return nil, invalid(reason + "，重试已耗尽")
}
func clone(p M) M {
	out := M{}
	for k, v := range p {
		out[k] = v
	}
	return out
}
