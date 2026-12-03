package app

// Glyph data for PDF embedding: where each glyph's outline lives (loca/glyf) and
// how wide it is (hmtx). The PDF writer needs both to place Arabic text and to
// build a /Widths array for the embedded font.

import (
	"encoding/binary"
	"errors"
	"fmt"
)

type fontGlyphs struct {
	glyf     []byte
	loca     []int32
	widths   []uint16
	numHM    int
	upem     uint16
	numGlyph uint16
}

func newFontGlyphs(tables map[string][]byte) (*fontGlyphs, error) {
	head, maxp := tables["head"], tables["maxp"]
	if len(head) < 54 || len(maxp) < 6 {
		return nil, errors.New("جداول head/maxp تالفة")
	}
	upem := binary.BigEndian.Uint16(head[18:20])
	if upem == 0 {
		return nil, errors.New("unitsPerEm في الخط صفر")
	}
	indexToLoc := int16(binary.BigEndian.Uint16(head[50:52]))
	numGlyph := binary.BigEndian.Uint16(maxp[4:6])
	locaRaw := tables["loca"]
	glyf := tables["glyf"]
	g := &fontGlyphs{glyf: glyf, upem: upem, numGlyph: numGlyph}
	n := int(numGlyph) + 1
	if indexToLoc == 0 {
		if len(locaRaw) < n*2 {
			return nil, errors.New("جدول loca ناقص")
		}
		g.loca = make([]int32, n)
		for i := 0; i < n; i++ {
			g.loca[i] = int32(binary.BigEndian.Uint16(locaRaw[i*2:])) * 2
		}
	} else {
		if len(locaRaw) < n*4 {
			return nil, errors.New("جدول loca ناقص")
		}
		g.loca = make([]int32, n)
		for i := 0; i < n; i++ {
			g.loca[i] = int32(binary.BigEndian.Uint32(locaRaw[i*4:]))
		}
	}
	for i := 1; i < n; i++ {
		if g.loca[i] < g.loca[i-1] {
			return nil, fmt.Errorf("جدول loca مش مرتب عند الجليف %d", i)
		}
	}
	if int(g.loca[n-1]) > len(glyf) {
		return nil, errors.New("جدول loca بيشاور بره جدول glyf")
	}
	hmtx := tables["hmtx"]
	hhea := tables["hhea"]
	if len(hmtx) < 4 || len(hhea) < 36 {
		return nil, errors.New("جداول hmtx/hhea تالفة")
	}
	g.numHM = int(binary.BigEndian.Uint16(hhea[34:36]))
	if g.numHM <= 0 || g.numHM > int(numGlyph) {
		g.numHM = int(numGlyph)
	}
	if len(hmtx) < g.numHM*4 {
		return nil, errors.New("جدول hmtx ناقص")
	}
	g.widths = make([]uint16, g.numHM)
	for i := 0; i < g.numHM; i++ {
		g.widths[i] = binary.BigEndian.Uint16(hmtx[i*4 : i*4+2])
	}
	return g, nil
}

// outline returns the raw glyph data (empty for a blank glyph such as space).
func (g *fontGlyphs) outline(gid uint16) ([]byte, error) {
	if int(gid) >= len(g.loca)-1 {
		return nil, fmt.Errorf("جليف رقم %d بره حدود الخط", gid)
	}
	start, end := g.loca[gid], g.loca[gid+1]
	if start == end {
		return nil, nil
	}
	return g.glyf[start:end], nil
}

// advance is the glyph width in 1000-unit text space, the space PDF /Widths uses.
func (g *fontGlyphs) advance(gid uint16) uint16 {
	var raw uint16
	if int(gid) < g.numHM {
		raw = g.widths[gid]
	} else if g.numHM > 0 {
		raw = g.widths[g.numHM-1]
	}
	return uint16(int32(raw) * 1000 / int32(g.upem))
}
