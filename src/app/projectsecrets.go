package app

// D7: simple native secrets scan for a project. Complements stream F. Values are
// always masked in the output, a full secret is never returned.

import (
	"bufio"
	"net/http"
	"os"
	"regexp"
	"strings"
)

type sdSecretHit struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Kind    string `json:"kind"`
	Preview string `json:"preview"`
}

var sdSecretPats = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"AWS access key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{"GitHub token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{30,}`)},
	{"Google API key", regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`)},
	{"Slack token", regexp.MustCompile(`xox[baprs]-[0-9A-Za-z\-]{10,}`)},
	{"OpenAI-style key", regexp.MustCompile(`sk-[A-Za-z0-9_\-]{24,}`)},
	{"Private key block", regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`)},
	{"Generic secret assignment", regexp.MustCompile(`(?i)(?:api[_-]?key|secret|token|passwd|password)["']?\s*[:=]\s*["']([A-Za-z0-9_\-/+=]{16,})["']`)},
}

func sdMask(s string) string {
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + strings.Repeat("*", 6) + "(" + itoaSD(len(s)) + " chars)"
}

func itoaSD(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func sdScanSecrets(root string) []sdSecretHit {
	var hits []sdSecretHit
	sdWalk(root, func(p, rel string, size int64) {
		if size > 1<<20 || !sdIsText(p) {
			return
		}
		f, err := os.Open(p)
		if err != nil {
			return
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		n := 0
		for sc.Scan() {
			n++
			line := sc.Text()
			for _, pat := range sdSecretPats {
				m := pat.re.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				val := m[0]
				if len(m) > 1 && m[1] != "" {
					val = m[1]
				}
				if pat.kind == "Private key block" {
					val = "-----BEGIN…"
				} else {
					val = sdMask(val)
				}
				hits = append(hits, sdSecretHit{rel, n, pat.kind, val})
				break
			}
		}
	})
	return hits
}

func (g *Gateway) registerProjectSecrets(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/secrets-scan", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("project")
		if name == "" {
			sdHint(w, "اختار مشروع الأول (project=)", map[string]any{"hits": []sdSecretHit{}})
			return
		}
		dir, ok := g.sdProjectDir(w, name)
		if !ok {
			return
		}
		hits := sdScanSecrets(dir)
		msg := "مالقيتش أسرار واضحة (فحص نمطي بسيط، مش ضمان كامل)."
		if len(hits) > 0 {
			msg = "لقيت أنماط شبه أسرار. راجعها وشيلها من الكود. القيم متخفية هنا."
		}
		jsonOut(w, map[string]any{"ok": true, "count": len(hits), "hits": hits, "message": msg})
	})
}
