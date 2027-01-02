package main

import (
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	deb "github.com/knqyf263/go-deb-version"
	rpm "github.com/knqyf263/go-rpm-version"
)

// Only public distribution, release and repository architecture enter source URLs.
type patchRule struct {
	Notice, Severity, Name, Arch, Source, Fixed, Module, Channel string
	CVEs                                                         []string
}
type bulletin struct {
	Rules   []patchRule
	Skipped int
}

var cveName = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)
var rockyNotice = regexp.MustCompile(`^RLSA-[0-9]{4}:[0-9]+$`)
var usnName = regexp.MustCompile(`^USN-[0-9]+-[0-9]+$`)
var repoLocation = regexp.MustCompile(`^repodata/[0-9a-f]{64}-updateinfo.xml.gz$`)
var elRelease = regexp.MustCompile(`(?:^|\.)el([0-9]+)(?:[._]|$)`)
var ubuntuSeries = map[string]string{"20.04": "focal", "22.04": "jammy", "24.04": "noble", "26.04": "resolute"}

func feedKey(i SecurityInventory) string {
	switch i.OS {
	case "rocky":
		major, _, _ := strings.Cut(i.Version, ".")
		if i.Manager == "rpm" && slices.Contains([]string{"8", "9", "10"}, major) && slices.Contains([]string{"x86_64", "aarch64"}, i.Arch) {
			return "rocky/" + major + "/" + i.Arch
		}
	case "ubuntu":
		if code := ubuntuSeries[i.Version]; code != "" && code == i.Codename && i.Manager == "dpkg" {
			return "ubuntu/" + code
		}
	}
	return ""
}

func versionOrder(manager, a, b string) (int, error) {
	if manager == "rpm" {
		if !packageField.MatchString(a) || !packageField.MatchString(b) {
			return 0, errors.New("invalid EVR")
		}
		av := rpm.NewVersion(a)
		return av.Compare(rpm.NewVersion(b)), nil
	}
	av, e := deb.NewVersion(a)
	if e != nil {
		return 0, e
	}
	bv, e := deb.NewVersion(b)
	if e != nil {
		return 0, e
	}
	return av.Compare(bv), nil
}

func publicData(url string) ([]byte, error) {
	client := http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Get(url)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if e != nil || len(b) >= 64<<20 {
		return nil, errors.New("download incomplete or oversized")
	}
	return b, nil
}

type sourceGet func(string) ([]byte, error)

func downloadBulletin(key string, get sourceGet) (bulletin, error) {
	parts := strings.Split(key, "/")
	var b bulletin
	if len(parts) == 2 && parts[0] == "ubuntu" && slices.Contains([]string{"focal", "jammy", "noble", "resolute"}, parts[1]) {
		data, e := get("https://security-metadata.canonical.com/oval/com.ubuntu." + parts[1] + ".usn.oval.xml.bz2")
		if e != nil {
			return b, e
		}
		e = parseUSN(io.LimitReader(bzip2.NewReader(bytes.NewReader(data)), 256<<20), parts[1], &b)
		if e != nil {
			return b, e
		}
	} else if len(parts) == 3 && parts[0] == "rocky" && slices.Contains([]string{"8", "9", "10"}, parts[1]) && slices.Contains([]string{"x86_64", "aarch64"}, parts[2]) {
		for _, channel := range []string{"BaseOS", "AppStream"} {
			base := "https://dl.rockylinux.org/pub/rocky/" + parts[1] + "/" + channel + "/" + parts[2] + "/os/"
			raw, e := get(base + "repodata/repomd.xml")
			if e != nil {
				return b, e
			}
			var index struct {
				Items []struct {
					Type     string `xml:"type,attr"`
					Location struct {
						Href string `xml:"href,attr"`
					} `xml:"location"`
					Checksum struct {
						Type  string `xml:"type,attr"`
						Value string `xml:",chardata"`
					} `xml:"checksum"`
				} `xml:"data"`
			}
			if e = xml.Unmarshal(raw, &index); e != nil {
				return b, e
			}
			before := len(b.Rules)
			for _, item := range index.Items {
				if item.Type != "updateinfo" {
					continue
				}
				if !repoLocation.MatchString(item.Location.Href) || item.Checksum.Type != "sha256" {
					return b, errors.New("unsupported Rocky metadata")
				}
				blob, e := get(base + item.Location.Href)
				if e != nil {
					return b, e
				}
				if digest(string(blob)) != item.Checksum.Value {
					return b, errors.New("Rocky checksum mismatch")
				}
				reader, e := gzip.NewReader(bytes.NewReader(blob))
				if e != nil {
					return b, e
				}
				e = parseRocky(io.LimitReader(reader, 128<<20), parts[1], channel, &b)
				reader.Close()
				if e != nil {
					return b, e
				}
			}
			if len(b.Rules) == before {
				return b, errors.New("empty Rocky channel")
			}
		}
	} else {
		return b, errors.New("unsupported distribution")
	}
	if len(b.Rules) == 0 {
		return b, errors.New("no supported security notices")
	}
	return b, nil
}

type noticeRef struct {
	Type   string `xml:"type,attr"`
	ID     string `xml:"id,attr"`
	Source string `xml:"source,attr"`
	Ref    string `xml:"ref_id,attr"`
}

func parseRocky(r io.Reader, major, channel string, b *bulletin) error {
	d := xml.NewDecoder(r)
	for {
		token, e := d.Token()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "update" {
			continue
		}
		var u struct {
			ID       string      `xml:"id"`
			Status   string      `xml:"status,attr"`
			Type     string      `xml:"type,attr"`
			Severity string      `xml:"severity"`
			Refs     []noticeRef `xml:"references>reference"`
			Sets     []struct {
				Module struct {
					Name   string `xml:"name,attr"`
					Stream string `xml:"stream,attr"`
				} `xml:"module"`
				Packages []struct {
					Name    string `xml:"name,attr"`
					Arch    string `xml:"arch,attr"`
					Epoch   string `xml:"epoch,attr"`
					Version string `xml:"version,attr"`
					Release string `xml:"release,attr"`
				} `xml:"package"`
			} `xml:"pkglist>collection"`
		}
		if e = d.DecodeElement(&u, &start); e != nil {
			return e
		}
		if u.Type != "security" || u.Status != "final" || !rockyNotice.MatchString(u.ID) {
			continue
		}
		var cves []string
		for _, ref := range u.Refs {
			if ref.Type == "cve" && cveName.MatchString(ref.ID) {
				cves = append(cves, ref.ID)
			}
		}
		if len(cves) == 0 {
			b.Skipped++
			continue
		}
		for _, set := range u.Sets {
			module := ""
			if set.Module.Name != "" {
				module = set.Module.Name + ":" + set.Module.Stream
			}
			for _, p := range set.Packages {
				el := elRelease.FindStringSubmatch(p.Release)
				if len(el) < 2 || el[1] != major || p.Arch == "src" || p.Version == "" || p.Name == "" {
					b.Skipped++
					continue
				}
				version := p.Version + "-" + p.Release
				if p.Epoch != "" && p.Epoch != "0" {
					version = p.Epoch + ":" + version
				}
				b.Rules = append(b.Rules, patchRule{Name: p.Name, Arch: p.Arch, Fixed: version, Module: module, Channel: channel, Severity: u.Severity, Notice: u.ID, CVEs: cves})
			}
		}
	}
}

type ovalCriteria struct {
	Op     string `xml:"operator,attr"`
	Negate bool   `xml:"negate,attr"`
	Ext    []struct {
		ID     string `xml:"definition_ref,attr"`
		Negate bool   `xml:"negate,attr"`
	} `xml:"extend_definition"`
	Tests []struct {
		ID     string `xml:"test_ref,attr"`
		Negate bool   `xml:"negate,attr"`
	} `xml:"criterion"`
	Children []ovalCriteria `xml:"criteria"`
}
type usnDefinition struct {
	Class      string       `xml:"class,attr"`
	ID         string       `xml:"id,attr"`
	Deprecated bool         `xml:"deprecated,attr"`
	Refs       []noticeRef  `xml:"metadata>reference"`
	Severity   string       `xml:"metadata>advisory>severity"`
	Criteria   ovalCriteria `xml:"criteria"`
}

// Evaluate only the exact inventory AND (one test OR another) subset.
// Kernel/environment gates, pattern variables and negations cannot be flattened.
func ovalTests(c ovalCriteria, prefix string) []string {
	if c.Negate || len(c.Ext) != 1 || c.Ext[0].Negate || c.Ext[0].ID != prefix+"def:100" || c.Op != "" && c.Op != "AND" {
		return nil
	}
	if len(c.Children) == 1 && len(c.Tests) == 0 {
		c = c.Children[0]
		if c.Negate || c.Op != "OR" || len(c.Ext) > 0 || len(c.Children) > 0 {
			return nil
		}
	} else if len(c.Children) > 0 || len(c.Tests) != 1 {
		return nil
	}
	var ids []string
	for _, test := range c.Tests {
		if !test.Negate {
			ids = append(ids, test.ID)
		}
	}
	return ids
}

type ovalLink struct{ obj, state string }

var debName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+$`)

func parseUSN(r io.Reader, code string, b *bulletin) error {
	prefix := "oval:com.ubuntu." + code + ":"
	var defs []usnDefinition
	tests := map[string]ovalLink{}
	objects := map[string]string{}
	states := map[string]string{}
	vars := map[string][]string{}
	d := xml.NewDecoder(r)
	for {
		t, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		se, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		var id string
		for _, attr := range se.Attr {
			if attr.Name.Local == "id" {
				id = attr.Value
			}
		}
		if !strings.HasPrefix(id, prefix) {
			continue
		}
		switch se.Name.Local {
		case "definition":
			var x usnDefinition
			if e = d.DecodeElement(&x, &se); e != nil {
				return e
			}
			if x.Class == "patch" && !x.Deprecated {
				defs = append(defs, x)
			}
		case "dpkginfo_test":
			var x struct {
				Check  string `xml:"check,attr"`
				Exists string `xml:"check_existence,attr"`
				Obj    struct {
					ID string `xml:"object_ref,attr"`
				} `xml:"object"`
				States []struct {
					ID string `xml:"state_ref,attr"`
				} `xml:"state"`
			}
			if e = d.DecodeElement(&x, &se); e != nil {
				return e
			}
			if x.Check == "at least one" && x.Exists == "at_least_one_exists" && len(x.States) == 1 {
				tests[id] = ovalLink{x.Obj.ID, x.States[0].ID}
			}
		case "dpkginfo_object":
			var x struct {
				Name struct {
					ID string `xml:"var_ref,attr"`
					Op string `xml:"operation,attr"`
				} `xml:"name"`
				Filters []string `xml:"filter"`
			}
			if e = d.DecodeElement(&x, &se); e != nil {
				return e
			}
			if len(x.Filters) == 0 && (x.Name.Op == "" || x.Name.Op == "equals") {
				objects[id] = x.Name.ID
			}
		case "dpkginfo_state":
			var x struct {
				EVR struct {
					Op    string `xml:"operation,attr"`
					Value string `xml:",chardata"`
				} `xml:"evr"`
				Other []struct{} `xml:",any"`
			}
			if e = d.DecodeElement(&x, &se); e != nil {
				return e
			}
			if len(x.Other) == 0 && x.EVR.Op == "less than" {
				states[id] = x.EVR.Value
			}
		case "constant_variable":
			var x struct {
				Values []string `xml:"value"`
			}
			if e = d.DecodeElement(&x, &se); e != nil {
				return e
			}
			vars[id] = x.Values
		}
	}
	for _, def := range defs {
		var notice string
		var cves []string
		for _, ref := range def.Refs {
			if ref.Source == "USN" && usnName.MatchString(ref.Ref) {
				notice = ref.Ref
			}
			if ref.Source == "CVE" && cveName.MatchString(ref.Ref) {
				cves = append(cves, ref.Ref)
			}
		}
		before := len(b.Rules)
		if notice != "" && len(cves) > 0 {
			for _, id := range ovalTests(def.Criteria, prefix) {
				link := tests[id]
				fixed := states[link.state]
				if _, e := deb.NewVersion(fixed); e != nil || fixed == "" {
					continue
				}
				channel := "Ubuntu"
				if strings.Contains(fixed, "~esm") || strings.Contains(fixed, "+esm") {
					channel = "ESM"
				}
				for _, n := range vars[objects[link.obj]] {
					if debName.MatchString(n) {
						b.Rules = append(b.Rules, patchRule{Notice: notice, Name: n, Fixed: fixed, CVEs: cves, Severity: def.Severity, Channel: channel})
					}
				}
			}
		}
		if before == len(b.Rules) {
			b.Skipped++
		}
	}
	return nil
}
