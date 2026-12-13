package app

// More real gates: declared dependencies, coverage, and a final check on a clean copy of the project.

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var nodeBuiltins = map[string]bool{}

func init() {
	for _, m := range strings.Fields("assert async_hooks buffer child_process cluster console constants crypto dgram diagnostics_channel dns domain events fs http http2 https inspector module net os path perf_hooks process punycode querystring readline repl stream string_decoder sys timers tls trace_events tty url util v8 vm wasi worker_threads zlib test") {
		nodeBuiltins[m] = true
	}
}

var bareImpRe = regexp.MustCompile(`(?:from\s+|import\s*\(\s*|require\s*\(\s*|^\s*import\s+)["']([^"'./][^"']*)["']`)

// gateDeps: every package a JS file imports must be a Node built-in or declared in package.json.
func gateDeps(dir string, files []srcFile) GateResult {
	id, name := "deps", "فحص الاعتماديات (كل مكتبة معلنة في package.json)"
	js := jsFiles(files)
	if len(js) == 0 {
		return na(id, name, "مفيش ملفات JS")
	}
	declared := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var p struct {
			Dependencies, DevDependencies, PeerDependencies, OptionalDependencies map[string]string
		}
		if json.Unmarshal(b, &p) == nil {
			for _, m := range []map[string]string{p.Dependencies, p.DevDependencies, p.PeerDependencies, p.OptionalDependencies} {
				for k := range m {
					declared[k] = true
				}
			}
		}
	}
	var f []Finding
	for _, sf := range js {
		for i, l := range sf.Lines {
			for _, m := range bareImpRe.FindAllStringSubmatch(l, -1) {
				pkg := strings.TrimPrefix(m[1], "node:")
				parts := strings.Split(pkg, "/")
				root := parts[0]
				if strings.HasPrefix(root, "@") && len(parts) > 1 {
					root += "/" + parts[1]
				}
				if nodeBuiltins[root] || nodeBuiltins[parts[0]] || declared[root] || strings.HasPrefix(m[1], "node:") {
					continue
				}
				f = append(f, Finding{sf.Rel, i + 1, "المكتبة دي مش معلنة في package.json: " + root})
			}
		}
	}
	return done(id, name, f)
}

var covRe = regexp.MustCompile(`all files\s*\|\s*([\d.]+)`)

// 198: ٦٠٪ كان رقم حطّيناه إحنا، مش شرط من صاحب البرنامج. بقى ملاحظة في التقرير
// ومابيوقفش نقطة، وبيتحاسب عليه في الفحص النهائي بس لو المشروع نفسه طلب حد أدنى.
const coverageDefaultNote = "ملاحظة، مفيش حد أدنى مطلوب من المشروع"

// covWantReq reads a coverage threshold the project itself asked for: a node flag in a
// script (--test-coverage-lines=NN) or a coverageThreshold value in package.json.
var covWantFlagRe = regexp.MustCompile(`--test-coverage-lines[= ](\d{1,3})`)
var covWantJSONRe = regexp.MustCompile(`"coverageThreshold"\s*:\s*(\d{1,3})`)

func coverageWant(pkg []byte) (int, bool) {
	if m := covWantFlagRe.FindSubmatch(pkg); m != nil {
		if n, err := strconv.Atoi(string(m[1])); err == nil && n > 0 && n <= 100 {
			return n, true
		}
	}
	if m := covWantJSONRe.FindSubmatch(pkg); m != nil {
		if n, err := strconv.Atoi(string(m[1])); err == nil && n > 0 && n <= 100 {
			return n, true
		}
	}
	return 0, false
}

// gateCoverage: for projects tested with node --test, line coverage is reported. It is
// only a failure when the project itself asked for a minimum.
func gateCoverage(dir string, files []srcFile) GateResult {
	id, name := "coverage", "تغطية الاختبارات"
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || !strings.Contains(string(b), "node --test") {
		return na(id, name, "مشروع مش بيستخدم node --test")
	}
	out, _, ran := run(dir, 3*time.Minute, "node", "--test", "--experimental-test-coverage")
	if !ran {
		return na(id, name, "node مش منصب")
	}
	m := covRe.FindStringSubmatch(out)
	if m == nil {
		return na(id, name, "ماقدرتش أقرا نسبة التغطية من الخرج")
	}
	pct, _ := strconv.ParseFloat(m[1], 64)
	want, asked := coverageWant(b)
	var f []Finding
	if asked && pct < float64(want) {
		f = append(f, Finding{"", 0, "التغطية " + m[1] + "٪ والمشروع طالب " + strconv.Itoa(want) + "٪ على الأقل"})
	}
	r := done(id, name, f)
	if len(f) == 0 {
		if asked {
			r.Note = "التغطية " + m[1] + "٪ والمشروع طالب " + strconv.Itoa(want) + "٪"
		} else {
			r.Note = "التغطية " + m[1] + "٪ — " + coverageDefaultNote
		}
	}
	return r
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if info != nil && scLinkType(info.Mode()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			if info.Name() == ".git" || info.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer in.Close()
		out, err := os.Create(filepath.Join(dst, rel))
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

// gateCleanCopy: the project must build and pass its tests from a clean copy (no leftovers from earlier runs).
func gateCleanCopy(dir string, files []srcFile) GateResult {
	id, name := "clean-copy", "فحص نهائي على نسخة نظيفة"
	if countExt(files, ".js", ".go", ".py", ".ts") == 0 {
		return na(id, name, "مفيش كود")
	}
	tmp, err := os.MkdirTemp("", "cleancopy-")
	if err != nil {
		return na(id, name, "ماقدرتش أعمل نسخة مؤقتة")
	}
	defer os.RemoveAll(tmp)
	if copyTree(dir, tmp) != nil {
		return na(id, name, "ماقدرتش أنسخ المشروع")
	}
	cf, err := loadSources(tmp)
	if err != nil {
		return na(id, name, err.Error())
	}
	t := gateTests(tmp, cf)
	if !t.Applicable {
		return na(id, name, "مفيش اختبارات تتشغل")
	}
	t.ID, t.Name = id, name
	return t
}
