package main

import (
	"context"

	"errors"
	"net"
	"net/http"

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
