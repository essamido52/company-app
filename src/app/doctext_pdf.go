package app

// PDF text extraction for doctext, standard library only. It reads the content
// streams, inflates the FlateDecode ones, and pulls the text out of the Tj / TJ
// operators. That covers the common text PDF a word processor exports. It does
// NOT do OCR: a scanned PDF has no text and says so plainly, and an encrypted
// PDF is refused instead of guessed at.

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"os"
	"strings"
)

// pdfStreams returns every stream payload, inflated when it is FlateDecode.
func pdfStreams(b []byte) [][]byte {
	var out [][]byte
	for {
		i := bytes.Index(b, []byte("stream"))
		if i < 0 {
			break
		}
		j := i + len("stream")
		if j < len(b) && b[j] == '\r' {
			j++
		}
		if j < len(b) && b[j] == '\n' {
			j++
		}
		k := bytes.Index(b[j:], []byte("endstream"))
		if k < 0 {
			break
		}
		payload := b[j : j+k]
		head := b[:i]
		if len(head) > 400 {
			head = head[len(head)-400:]
		}
		if bytes.Contains(head, []byte("/FlateDecode")) {
			zr, err := zlib.NewReader(bytes.NewReader(payload))
			if err == nil {
				if raw, rerr := io.ReadAll(io.LimitReader(zr, docTextMaxBytes)); rerr == nil {
					out = append(out, raw)
				}
				zr.Close()
			}
		} else {
			out = append(out, payload)
		}
		b = b[j+k+len("endstream"):]
	}
	return out
}

// pdfStrings pulls the visible text out of one decoded content stream.
func pdfStrings(content []byte) string {
	var b strings.Builder
	s := content
	for i := 0; i < len(s); i++ {
		if s[i] != '(' {
			continue
		}
		var cur strings.Builder
		depth := 1
		i++
		for ; i < len(s) && depth > 0; i++ {
			c := s[i]
			switch c {
			case '\\':
				i++
				if i >= len(s) {
					break
				}
				switch s[i] {
				case 'n', 'r':
					cur.WriteByte('\n')
				case 't':
					cur.WriteByte('\t')
				default:
					cur.WriteByte(s[i])
				}
			case '(':
				depth++
				cur.WriteByte(c)
			case ')':
				depth--
				if depth > 0 {
					cur.WriteByte(c)
				}
			default:
				cur.WriteByte(c)
			}
		}
		window := s[i:]
		if len(window) > 24 {
			window = window[:24]
		}
		if bytes.Contains(window, []byte("Tj")) || bytes.Contains(window, []byte("TJ")) || bytes.Contains(window, []byte("'")) {
			b.WriteString(cur.String())
		}
	}
	return b.String()
}

// pdfTextFromFile is the entry point used by doctext.
func pdfTextFromFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("الملف مش موجود")
	}
	if len(b) > docTextMaxBytes {
		return "", errors.New("الملف كبير أكتر من 8 ميجا، قسّمه الأول")
	}
	if bytes.Contains(b, []byte("/Encrypt")) {
		return "", errors.New("PDF مشفّر، مش هحاول أخمّن محتواه. شيل التشفير الأول")
	}
	var parts []string
	for _, st := range pdfStreams(b) {
		if t := pdfStrings(st); strings.TrimSpace(t) != "" {
			parts = append(parts, t)
		}
	}
	text := tidyDocText(strings.Join(parts, "\n"))
	if text == "" {
		return "", errors.New("مفيش نص مقروء في الـPDF. غالبًا ده ملف ممسوح (صور) ومحتاج OCR، وده مش موجود هنا")
	}
	return text, nil
}
