package app

import "testing"

func TestStreamD_ProjectStats(t *testing.T) {
	g := sdTestGW(t)
	d := sdNewProject(t, g, "st")
	sdWriteFile(t, d, "a.go", "a\nb\nc\n")
	sdWriteFile(t, d, "b.go", "x")
	sdWriteFile(t, d, "c.py", "1\n2\n")
	sdWriteFile(t, d, "img.bin", "a\x00b\n")
	sdWriteFile(t, d, "node_modules/x/i.js", "1\n2\n3\n")
	f, l, langs := sdProjectStats(d)
	if f != 4 || l != 6 || len(langs) != 2 || langs[0].Language != "Go" || langs[0].Lines != 4 || langs[0].Files != 2 {
		t.Fatalf("%d %d %+v", f, l, langs)
	}
	c, o := sdDo(t, sdMux(g), "GET", "/api/d/project-stats?project=st", nil)
	if c != 200 || o["lines"] != float64(6) {
		t.Fatalf("%v", o)
	}
}
