package app

import "testing"

func TestGlyphOutlinesAndWidths(t *testing.T) {
	tables, err := pdfFontReady()
	if err != nil {
		t.Fatal(err)
	}
	cm, err := parseCMap(tables["cmap"])
	if err != nil {
		t.Fatal(err)
	}
	gl, err := newFontGlyphs(tables)
	if err != nil {
		t.Fatalf("glyph tables must parse: %v", err)
	}
	if gl.upem == 0 || gl.numGlyph < 100 {
		t.Fatalf("font metrics look wrong: upem=%d glyphs=%d", gl.upem, gl.numGlyph)
	}
	widths := map[rune]uint16{}
	for _, r := range []rune{'ا', 'ب', 'م', 'ي', ' '} {
		gid, err := cm.glyph(r)
		if err != nil {
			t.Fatalf("%q: %v", r, err)
		}
		w := gl.advance(gid)
		if r != ' ' && w == 0 {
			t.Fatalf("%q has zero advance width", r)
		}
		widths[r] = w
		out, err := gl.outline(gid)
		if err != nil {
			t.Fatalf("%q outline: %v", r, err)
		}
		if r != ' ' && len(out) == 0 {
			t.Fatalf("%q has no outline", r)
		}
	}
	if widths['ا'] == widths['م'] && widths['م'] == widths['ب'] {
		t.Fatal("all glyph widths identical: hmtx not read correctly")
	}
	if _, err := gl.outline(gl.numGlyph + 5); err == nil {
		t.Fatal("out-of-range glyph must be refused")
	}
}
