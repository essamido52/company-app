package app

import "testing"

const sdCL = "# Changelog\n\n## [0.3.0] - 2026\n- c\n\n## 0.2.0\n- b\n\n## v0.1.0\n- a\n"

func TestStreamD_WhatsNew(t *testing.T) {
	secs := sdParseChangelog(sdCL)
	if len(secs) != 3 || secs[0].Version != "0.3.0" || secs[2].Version != "0.1.0" || secs[1].Body == "" {
		t.Fatalf("%+v", secs)
	}
	if n := sdNewSince(secs, "0.1.0", "0.3.0"); len(n) != 2 || n[1].Version != "0.2.0" {
		t.Fatalf("%+v", n)
	}
	if n := sdNewSince(secs, "0.3.0", "0.3.0"); n != nil {
		t.Fatal("up to date")
	}
	if n := sdNewSince(secs, "", "0.2.0"); len(n) != 1 || n[0].Version != "0.2.0" {
		t.Fatalf("first run shows current only: %+v", n)
	}
	if n := sdNewSince(secs, "9.9.9", "0.3.0"); len(n) != 3 {
		t.Fatal("unknown seen shows everything above")
	}
}

func TestStreamD_WhatsNewHTTP(t *testing.T) {
	g := sdTestGW(t)
	m := sdMux(g)
	if _, o := sdDo(t, m, "GET", "/api/d/whatsnew", nil); o["empty"] != true {
		t.Fatal("no changelog is a hint")
	}
	sdWriteFile(t, g.P.Root, "CHANGELOG.md", "## "+Version+"\n- x\n")
	_, o := sdDo(t, m, "GET", "/api/d/whatsnew", nil)
	if o["sections"] == nil {
		t.Fatalf("%v", o)
	}
	sdDo(t, m, "POST", "/api/d/whatsnew/seen", nil)
	if _, o := sdDo(t, m, "GET", "/api/d/whatsnew", nil); o["empty"] != true {
		t.Fatal("seen hides it")
	}
}
