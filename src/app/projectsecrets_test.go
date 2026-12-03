package app

import (
	"strings"
	"testing"
)

func TestStreamD_ProjectSecrets(t *testing.T) {
	g := sdTestGW(t)
	d := sdNewProject(t, g, "sec")
	aws := "AKIA" + "ABCDEFGHIJKLMNOP"
	sdWriteFile(t, d, "a.env", "KEY="+aws+"\n")
	sdWriteFile(t, d, "b.py", "password = \"hunter2hunter2hunter2\"\nok = 'short'\n")
	sdWriteFile(t, d, "c.pem", "-----BEGIN RSA PRIVATE KEY-----\nxx\n")
	sdWriteFile(t, d, "clean.go", "package x\n")
	sdWriteFile(t, d, "bin.dat", "AKIA"+"ABCDEFGHIJKLMNOP\x00")
	hits := sdScanSecrets(d)
	kinds := map[string]bool{}
	for _, h := range hits {
		kinds[h.Kind] = true
		if strings.Contains(h.Preview, "ABCDEFGHIJKLMNOP") || strings.Contains(h.Preview, "hunter2hunter2") {
			t.Fatalf("secret leaked in preview: %q", h.Preview)
		}
	}
	if len(hits) != 3 || !kinds["AWS access key"] || !kinds["Generic secret assignment"] || !kinds["Private key block"] {
		t.Fatalf("%+v", hits)
	}
	m := sdMux(g)
	c, o := sdDo(t, m, "GET", "/api/d/secrets-scan?project=sec", nil)
	if c != 200 || o["count"] != float64(3) {
		t.Fatalf("%d %v", c, o)
	}
	sdNewProject(t, g, "clean")
	_, o = sdDo(t, m, "GET", "/api/d/secrets-scan?project=clean", nil)
	if o["count"] != float64(0) {
		t.Fatal("clean project")
	}
}
