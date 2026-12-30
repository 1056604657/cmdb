package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGitLabSettings(t *testing.T) {
	source := GitLabSource{URL: "https://10.12.3.2:8443/apps/gitlab/", Project: "77", Branch: "release/main", Directory: "/automation/ansible/"}
	if msg := source.validate(false); msg != "" || source.Directory != "automation/ansible" {
		t.Fatal(msg)
	}
	for _, uri := range []string{"http://gitlab", "https://user:pwd@gitlab", "https://gitlab?token=a", "https://gitlab/../bad", "https://gitlab:0", "https://127.0.0.1", "https://169.254.169.254", "https://[::1]", "https://100.100.100.200"} {
		x := source
		x.URL = uri
		if x.validate(false) == "" {
			t.Errorf("accepted %s", uri)
		}
	}
	for _, path := range []string{"..", "../path", "root/../file", "/etc", "a//b", "file%2fdir", "a?b", "a\\b", "a.lock"} {
		if gitPath(path) {
			t.Errorf("accepted %s", path)
		}
	}
	if gitAddressAllowed(net.ParseIP("::ffff:169.254.169.254"), false) || !gitAddressAllowed(net.ParseIP("192.168.0.1"), true) {
		t.Fatal("VPC address policy")
	}
}

func TestGitLabHTTPRequiresPrivateDestination(t *testing.T) {
	s := GitLabSource{Project: "ops/test", Branch: "main"}
	for _, address := range []string{"http://10.0.0.7:8080/gitlab", "http://172.16.0.5", "http://192.168.40.3", "http://[fd12:1234::5]", "http://git.internal", "HTTP://git.internal"} {
		s.URL = address
		if s.validate(false) == "" || s.validate(true) != "" {
			t.Errorf("HTTP opt-in policy for %s", address)
		}
	}
	for _, host := range []string{"127.0.0.1", "0.0.0.0", "169.254.169.254", "100.100.100.200", "203.0.113.5", "[::1]", "[fd00:ec2::254]", "[::ffff:203.0.113.5]", "[2001:db8::2]"} {
		s.URL = "http://" + host
		if s.validate(true) == "" {
			t.Errorf("accepted %s", host)
		}
	}
	s.URL = "http://git.internal"
	s.CA = "invalid"
	if msg := s.validate(true); !strings.Contains(msg, "HTTP 不使用 CA") {
		t.Fatal(msg)
	}
	s.CA = ""
	client, err := s.client()
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	// Exercise the actual dial check independently of the hostname in the form.
	dial := client.Transport.(*http.Transport).DialContext
	for _, addr := range []string{"127.0.0.1:80", "203.0.113.5:80", "[::ffff:169.254.169.254]:80"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, err := dial(ctx, "tcp", addr)
		cancel()
		if conn != nil {
			conn.Close()
		}
		if !errors.Is(err, errGitLabAddress) {
			t.Fatalf("dial of %s was not blocked: %v", addr, err)
		}
	}
}

func TestGitLabReadCatalog(t *testing.T) {
	const manifest = "version: 1\nplaybooks:\n  - id: inspect\n    title: Linux 巡检\n    path: playbooks/check.yml\n    group: cmdb_targets\n"
	const token = "dummy-token"
	commit := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name, body, expected string
		status               int
	}{
		{"ok", manifest, "", 200},
		{"api rejection", "", "拒绝访问", 403},
		{"redirect", "", "重定向", 302},
		{"missing", "", "找不到", 404},
		{"invalid manifest", "version: 3", "版本 1", 200},
		{"extra document", manifest + "---\nversion: 2", "版本 1", 200},
		{"escape", strings.Replace(manifest, "check", "../check", 1), "相对路径", 200},
		{"duplicate", manifest + manifest[strings.Index(manifest, "  - id"):], "不能重复", 200},
		{"different commit", manifest, "版本不一致", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := GitLabSource{Project: "ops/infra/private", Branch: "release/new", Directory: "automation/ansible"}
			ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("PRIVATE-TOKEN") != token {
					t.Error("missing read token")
				}
				if tc.status != 200 {
					w.Header().Set("Location", "https://redirect.invalid")
					http.Error(w, token, tc.status)
					return
				}
				path := "automation/ansible/catalog.yml"
				body, ref, id := tc.body, s.Branch, commit
				if strings.HasSuffix(r.URL.Path, "check.yml") {
					path, body, ref = "automation/ansible/playbooks/check.yml", "---\n- hosts: cmdb_targets", commit
					if tc.name == "different commit" {
						id = strings.Repeat("b", 40)
					}
				}
				if r.URL.EscapedPath() != "/gitlab/api/v4/projects/ops%2Finfra%2Fprivate/repository/files/"+url.PathEscape(path) || r.URL.Query().Get("ref") != ref {
					t.Error("unexpected endpoint or revision", r.URL)
				}
				json.NewEncoder(w).Encode(M{"file_path": path, "commit_id": id, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(body))})
			}))
			defer ts.Close()
			s.URL = ts.URL + "/gitlab"
			ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw}))
			if _, err := gitRoots(ca + "-----BEGIN PRIVATE KEY-----\n"); err == nil {
				t.Fatal("accepted key")
			}
			s.CA = ca
			client, err := s.client()
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			// Only the isolated test server may use loopback.
			client.Transport.(*http.Transport).DialContext = (&net.Dialer{}).DialContext
			result, msg := s.catalog(context.Background(), client, token)
			if tc.expected == "" {
				if msg != "" || result.Commit != commit || result.SyncedAt == nil || len(result.Playbooks) != 1 || result.Playbooks[0].Title != "Linux 巡检" {
					t.Fatal(msg, result)
				}
			} else if !strings.Contains(msg, tc.expected) || strings.Contains(msg, token) || result.Commit != "" {
				t.Fatal(msg)
			}
		})
	}
}
