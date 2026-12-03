package app

// Arabic font for PDF export. The font ships inside the program (embedded), so a
// PDF with Arabic text works on any machine with nothing installed. Licence:
// SIL Open Font License 1.1, kept next to the file in assets/fonts/OFL.txt, and
// the font name is named in the help text of the PDF feature.

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
)

//go:embed assets/fonts/NotoNaskhArabic-Regular.ttf
var pdfArabicFont []byte

const (
	pdfArabicFontName    = "Noto Naskh Arabic"
	pdfArabicFontLicense = "SIL Open Font License 1.1"
)

// sfntTables reads the TrueType table directory. PDF embedding needs the real
// table bytes: cmap to map runes to glyphs, glyf+loca for the outlines,
// hmtx for widths and head/maxp for the font descriptor.
func sfntTables(data []byte) (map[string][]byte, error) {
	if len(data) < 12 {
		return nil, errors.New("الخط مش ملف TrueType صالح: الملف قصير")
	}
	ver := binary.BigEndian.Uint32(data[0:4])
	if ver != 0x00010000 && ver != 0x74727565 {
		return nil, errors.New("الخط مش TrueType (النسخة مش مدعومة)")
	}
	n := int(binary.BigEndian.Uint16(data[4:6]))
	if n <= 0 || n > 512 || len(data) < 12+n*16 {
		return nil, errors.New("جدول جداول الخط تالف")
	}
	out := make(map[string][]byte, n)
	for i := 0; i < n; i++ {
		rec := data[12+i*16 : 12+i*16+16]
		tag := string(rec[0:4])
		off := int(binary.BigEndian.Uint32(rec[8:12]))
		length := int(binary.BigEndian.Uint32(rec[12:16]))
		if off < 0 || length < 0 || off+length > len(data) {
			return nil, fmt.Errorf("جدول %s خارج حدود الملف", tag)
		}
		out[tag] = data[off : off+length]
	}
	return out, nil
}

// pdfFontReady checks that the embedded font carries everything the PDF writer
// needs before any text is emitted, so a broken embed fails loudly and early
// instead of printing empty boxes.
func pdfFontReady() (map[string][]byte, error) {
	t, err := sfntTables(pdfArabicFont)
	if err != nil {
		return nil, err
	}
	for _, need := range []string{"cmap", "glyf", "loca", "hmtx", "head", "maxp"} {
		if len(t[need]) == 0 {
			return nil, fmt.Errorf("الخط المنضم ناقص جدول %s، التصدير العربي مش هيطلع صح", need)
		}
	}
	if len(t["maxp"]) < 6 {
		return nil, errors.New("جدول maxp تالف")
	}
	if glyphs := binary.BigEndian.Uint16(t["maxp"][4:6]); glyphs == 0 {
		return nil, errors.New("الخط مفيهوش ولا جليف")
	}
	return t, nil
}

// fontCMap is the piece of cmap the writer needs: rune -> glyph index.
type fontCMap struct {
	m map[rune]uint16
}

// parseCMap reads cmap format 4 (the Unicode BMP table Arabic fonts carry).
// Format 12 is also accepted for runes above the BMP. Anything else is refused
// loudly, because a silent empty map would print empty boxes.
func parseCMap(data []byte) (*fontCMap, error) {
	if len(data) < 4 {
		return nil, errors.New("جدول cmap تالف")
	}
	n := int(binary.BigEndian.Uint16(data[2:4]))
	if n == 0 || len(data) < 4+n*8 {
		return nil, errors.New("جدول cmap مفيهوش جداول فرعية")
	}
	best := -1
	var bestFmt uint16
	for i := 0; i < n; i++ {
		rec := data[4+i*8 : 4+i*8+8]
		platform := binary.BigEndian.Uint16(rec[0:2])
		encoding := binary.BigEndian.Uint16(rec[2:4])
		off := int(binary.BigEndian.Uint32(rec[4:8]))
		if off < 0 || off+2 > len(data) {
			continue
		}
		format := binary.BigEndian.Uint16(data[off : off+2])
		unicode := platform == 0 || (platform == 3 && (encoding == 1 || encoding == 10))
		if !unicode {
			continue
		}
		if format == 4 && bestFmt != 4 {
			best, bestFmt = off, format
		} else if format == 12 && best < 0 {
			best, bestFmt = off, format
		}
	}
	if best < 0 {
		return nil, errors.New("الخط مفيهوش جدول unicode صالح، مش هقدر أطلع العربي")
	}
	cm := &fontCMap{m: map[rune]uint16{}}
	if bestFmt == 12 {
		if err := cm.readFormat12(data[best:]); err != nil {
			return nil, err
		}
		return cm, nil
	}
	if err := cm.readFormat4(data[best:]); err != nil {
		return nil, err
	}
	return cm, nil
}

func (c *fontCMap) readFormat4(d []byte) error {
	if len(d) < 14 {
		return errors.New("جدول cmap format 4 تالف")
	}
	segX2 := int(binary.BigEndian.Uint16(d[6:8]))
	seg := segX2 / 2
	need := 16 + segX2*4
	if seg == 0 || len(d) < need {
		return errors.New("جدول cmap format 4 ناقص")
	}
	end := 14
	start := end + segX2 + 2
	delta := start + segX2
	rangeOff := delta + segX2
	for i := 0; i < seg; i++ {
		endC := rune(binary.BigEndian.Uint16(d[end+i*2:]))
		startC := rune(binary.BigEndian.Uint16(d[start+i*2:]))
		dv := int16(binary.BigEndian.Uint16(d[delta+i*2:]))
		ro := int(binary.BigEndian.Uint16(d[rangeOff+i*2:]))
		if startC > endC || endC == 0xFFFF && startC == 0xFFFF {
			continue
		}
		for r := startC; r <= endC && r < 0xFFFF; r++ {
			var g uint16
			if ro == 0 {
				g = uint16(int32(r) + int32(dv))
			} else {
				pos := rangeOff + i*2 + ro + int(r-startC)*2
				if pos+2 > len(d) {
					continue
				}
				g = binary.BigEndian.Uint16(d[pos:])
				if g != 0 {
					g = uint16(int32(g) + int32(dv))
				}
			}
			if g != 0 {
				c.m[r] = g
			}
		}
	}
	return nil
}

func (c *fontCMap) readFormat12(d []byte) error {
	if len(d) < 16 {
		return errors.New("جدول cmap format 12 تالف")
	}
	groups := int(binary.BigEndian.Uint32(d[12:16]))
	if groups <= 0 || len(d) < 16+groups*12 {
		return errors.New("جدول cmap format 12 ناقص")
	}
	for i := 0; i < groups; i++ {
		g := d[16+i*12 : 16+i*12+12]
		startC := rune(binary.BigEndian.Uint32(g[0:4]))
		endC := rune(binary.BigEndian.Uint32(g[4:8]))
		startG := binary.BigEndian.Uint32(g[8:12])
		if endC < startC || endC-startC > 0x10000 {
			continue
		}
		for r := startC; r <= endC; r++ {
			c.m[r] = uint16(startG + uint32(r-startC))
		}
	}
	return nil
}

// glyph returns the glyph index for a rune, or an error naming the rune. The
// writer refuses to emit a character it cannot map: no silent boxes.
func (c *fontCMap) glyph(r rune) (uint16, error) {
	if g, ok := c.m[r]; ok && g != 0 {
		return g, nil
	}
	return 0, fmt.Errorf("الخط المنضم ماعندوش شكل للحرف %q (U+%04X)، التصدير اتوقف بدل ما يطبع مربعات", r, r)
}
