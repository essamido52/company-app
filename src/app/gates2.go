package app

// Extra real gates, ideas ported from Mo's older Sovereign gates-engine (rewritten in Go).

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func jsFiles(files []srcFile) []srcFile {
	var o []srcFile
	for _, f := range files {
		switch f.Ext {
		case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
			o = append(o, f)
		}
	}
	return o
}

func na(id, name, note string) GateResult {
	return GateResult{ID: id, Name: name, Applicable: false, Note: note}
}

func done(id, name string, f []Finding) GateResult {
	return GateResult{ID: id, Name: name, Applicable: true, Passed: len(f) == 0, Findings: f}
}

var (
	whileTrueRe = regexp.MustCompile(`^\s*(while\s*\(\s*true\s*\)|for\s*\(\s*;\s*;\s*\)|while\s+True\s*:|loop\s*\{)`)
	exitRe      = regexp.MustCompile(`\b(break|return|throw|raise|await|sleep|time\.Sleep|yield)\b`)
)

// gateInfiniteLoops: a while(true)/for(;;)/while True loop whose body never breaks, returns, throws or waits.
func gateInfiniteLoops(files []srcFile) GateResult {
	id, name := "loops", "كشف اللفّات اللانهائية"
	var f []Finding
	n := 0
	for _, sf := range files {
		if !codeExt[sf.Ext] || sf.Ext == ".html" || sf.Ext == ".css" {
			continue
		}
		n++
		for i, l := range sf.Lines {
			if !whileTrueRe.MatchString(l) {
				continue
			}
			indent := len(l) - len(strings.TrimLeft(l, " \t"))
			body := ""
			depth := strings.Count(l, "{") - strings.Count(l, "}")
			for j := i + 1; j < len(sf.Lines) && j < i+400; j++ {
				lj := sf.Lines[j]
				if sf.Ext == ".py" {
					if strings.TrimSpace(lj) != "" && len(lj)-len(strings.TrimLeft(lj, " \t")) <= indent {
						break
					}
				} else {
					depth += strings.Count(lj, "{") - strings.Count(lj, "}")
					if depth <= 0 {
						break
					}
				}
				body += lj + "\n"
			}
			if !exitRe.MatchString(body) {
				f = append(f, Finding{sf.Rel, i + 1, "لفّة لانهائية من غير break أو return أو انتظار"})
			}
		}
	}
	if n == 0 {
		return na(id, name, "مفيش ملفات كود")
	}
	return done(id, name, f)
}

var (
	reqRe    = regexp.MustCompile(`\brequire\s*\(`)
	impRe    = regexp.MustCompile(`^\s*import\s+[\w{*\s,}$]+\s+from\s+|^\s*import\s+["']`)
	modExpRe = regexp.MustCompile(`\bmodule\.exports\b`)
	expRe    = regexp.MustCompile(`^\s*export\s+(default|const|function|class|\{)`)
)

// gateModuleMix: ESM import/export mixed with CommonJS require/module.exports in one file crashes at run time.
func gateModuleMix(files []srcFile) GateResult {
	id, name := "module-mix", "كشف خلط ESM و CommonJS"
	js := jsFiles(files)
	if len(js) == 0 {
		return na(id, name, "مفيش ملفات JS")
	}
	var f []Finding
	for _, sf := range js {
		esm, cjs := 0, 0
		for i, l := range sf.Lines {
			if impRe.MatchString(l) || expRe.MatchString(l) {
				if esm == 0 {
					esm = i + 1
				}
			}
			if (reqRe.MatchString(l) && !strings.Contains(l, "createRequire")) || modExpRe.MatchString(l) {
				if cjs == 0 {
					cjs = i + 1
				}
			}
		}
		if esm > 0 && cjs > 0 {
			f = append(f, Finding{sf.Rel, cjs, "الملف بيخلط import/export مع require/module.exports وده بيوقع وقت التشغيل"})
		}
	}
	return done(id, name, f)
}

var relImpRe = regexp.MustCompile(`(?:from\s+|import\s*\(\s*|require\s*\(\s*|import\s+)["'](\.{1,2}/[^"']+)["']`)

// gateImports: relative imports must point at a file that exists.
func gateImports(dir string, files []srcFile) GateResult {
	id, name := "imports", "كشف الاستيراد المكسور"
	js := jsFiles(files)
	if len(js) == 0 {
		return na(id, name, "مفيش ملفات JS")
	}
	var f []Finding
	for _, sf := range js {
		base := filepath.Dir(filepath.Join(dir, sf.Rel))
		for i, l := range sf.Lines {
			for _, m := range relImpRe.FindAllStringSubmatch(l, -1) {
				p := filepath.Join(base, m[1])
				ok := false
				for _, c := range []string{"", ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".json", "/index.js", "/index.ts", "/index.tsx", "/index.mjs"} {
					if st, err := os.Stat(p + c); err == nil && !st.IsDir() {
						ok = true
						break
					}
				}
				if !ok {
					f = append(f, Finding{sf.Rel, i + 1, "الاستيراد ده مش موجود: " + m[1]})
				}
			}
		}
	}
	return done(id, name, f)
}

var fakeTelRe = []lineRule{
	{regexp.MustCompile(`(?i)(latency|ping|uptime|temperature|cpu|memory|usage|count|total|price|balance)\w*\s*[:=]\s*.*(Math\.random|random\.(random|randint|uniform)|rand\.(Int|Float))`), "رقم عشوائي بيتعرض كأنه بيانات حقيقية", true},
}

func gateFakeData(files []srcFile) GateResult {
	return simpleGate("fake-data", "كشف الأرقام العشوائية المتنكرة كبيانات", files, fakeTelRe)
}

var a11yRe = []lineRule{
	{regexp.MustCompile(`(?i)<(div|span)\b[^>]*\bon[Cc]lick\s*=`), "div أو span قابل للضغط بدل button", true},
}

func gateA11y(files []srcFile) GateResult {
	var ui []srcFile
	for _, sf := range files {
		switch sf.Ext {
		case ".html", ".jsx", ".tsx":
			ui = append(ui, sf)
		}
	}
	if len(ui) == 0 {
		return na("a11y", "فحص الواجهة (وصول وعناصر سليمة)", "مفيش ملفات واجهة")
	}
	r := simpleGate("a11y", "فحص الواجهة (وصول وعناصر سليمة)", ui, a11yRe)
	img, alt := regexp.MustCompile(`(?i)<img\b[^>]*>`), regexp.MustCompile(`(?i)\balt\s*=`)
	for _, sf := range ui {
		for i, l := range sf.Lines {
			for _, m := range img.FindAllString(l, -1) {
				if !alt.MatchString(m) {
					r.Findings = append(r.Findings, Finding{sf.Rel, i + 1, "صورة من غير alt"})
				}
			}
		}
	}
	r.Passed = len(r.Findings) == 0
	return r
}
