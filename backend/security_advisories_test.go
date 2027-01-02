package main

import (
	"os"
	"strings"
	"testing"
)

func TestOfficialReleaseFiles(t *testing.T) {
	dir := os.Getenv("CMDB_TEST_METADATA")
	if dir == "" {
		t.Skip("optional upstream files")
	}
	for _, key := range []string{"rocky/9/x86_64", "ubuntu/jammy"} {
		b, e := downloadBulletin(key, func(url string) ([]byte, error) {
			file := "jammy.bz2"
			for _, repo := range []string{"BaseOS", "AppStream"} {
				if strings.Contains(url, "/"+repo+"/") {
					file = repo + ".gz"
					if strings.HasSuffix(url, ".xml") {
						file = repo + ".xml"
					}
				}
			}
			return os.ReadFile(dir + "/" + file)
		})
		if e != nil || len(b.Rules) < 100 {
			t.Fatal(key, e, len(b.Rules))
		}
		t.Log(key, len(b.Rules), "rules", b.Skipped, "unsupported")
	}
}
func TestVendorVersion(t *testing.T) {
	for _, row := range [][3]string{{"rpm", "1:3.1-12.el9", "2:1-1.el9"}, {"rpm", "1.1-2.el9", "1.1-11.el9"}, {"dpkg", "1:1~rc1-1", "1:1-1"}, {"dpkg", "1.2-1ubuntu2", "1.2-1ubuntu10"}} {
		if n, e := versionOrder(row[0], row[1], row[2]); n >= 0 || e != nil {
			t.Fatal(row, n, e)
		}
	}
}
