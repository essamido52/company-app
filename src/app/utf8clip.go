package app

// Cutting text with s[:n] cuts bytes, not characters: Arabic and any other multi-byte
// text loses its last character in half and the result is invalid UTF-8, which then breaks
// JSON and shows up as a broken glyph. Every byte-budget cut goes through these two.
import "unicode/utf8"

// utf8clip keeps at most n bytes of s, ending on a character boundary.
func utf8clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// utf8tail keeps the last n bytes of s, starting on a character boundary.
func utf8tail(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	start := len(s) - n
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
