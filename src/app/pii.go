package app

// PII redaction: strips personal data from outgoing prompts before they leave the
// machine for a cloud provider (privacy by default, part of the sovereignty rules).
// Cards are verified with Luhn so ordinary numbers in code survive; e-mails, phone
// numbers with a country/leading-zero shape, and IPv4 addresses are masked. Code
// blocks are left untouched only when no PII pattern matches. Redaction is on by
// default and can be switched off in Settings (/api/settings).

import (
	"regexp"
	"strings"
)

var (
	piiEmailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	piiPhoneRe = regexp.MustCompile(`\b(?:\+?\d{1,3}[\s\-])?(?:\(\d{2,4}\)[\s\-])?\d{3,4}[\s\-]\d{3,4}[\s\-]\d{3,4}\b|\b\+\d{9,15}\b`)
	piiCardRe  = regexp.MustCompile(`\b(?:\d[ \-]?){13,19}\b`)
	piiIPv4Re  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

func luhnOK(digits string) bool {
	sum, dbl := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if dbl {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		dbl = !dbl
	}
	return sum > 0 && sum%10 == 0
}

// redactPII masks PII in one text and reports whether anything changed.
func redactPII(s string) (string, bool) {
	out := s
	changed := false
	if r := piiEmailRe.ReplaceAllString(out, "[بريد محذوف]"); r != out {
		out, changed = r, true
	}
	out = piiCardRe.ReplaceAllStringFunc(out, func(m string) string {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, m)
		if luhnOK(digits) {
			changed = true
			return "[بطاقة محذوفة]"
		}
		return m
	})
	if r := piiPhoneRe.ReplaceAllStringFunc(out, func(m string) string {
		d := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, m)
		if len(d) >= 9 && (strings.ContainsAny(m, "+- ") || len(d) >= 10) {
			changed = true
			return "[رقم محذوف]"
		}
		return m
	}); r != out {
		out = r
	}
	if r := piiIPv4Re.ReplaceAllStringFunc(out, func(m string) string {
		if strings.HasPrefix(m, "127.") || strings.HasPrefix(m, "0.") {
			return m // loopback and non-routable stay: configs need them
		}
		changed = true
		return "[عنوان محذوف]"
	}); r != out {
		out = r
	}
	return out, changed
}

// redactRequestPII masks PII in every message content of an OpenAI-shaped request.
func redactRequestPII(req map[string]any) bool {
	msgs, ok := req["messages"].([]any)
	if !ok {
		return false
	}
	changed := false
	for _, m := range msgs {
		mm, ok := m.(map[string]any)
		if !ok {
			continue
		}
		switch c := mm["content"].(type) {
		case string:
			if r, ch := redactPII(c); ch {
				mm["content"] = r
				changed = true
			}
		}
	}
	return changed
}
