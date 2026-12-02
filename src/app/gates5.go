package app

// Beyond the core 20: performance/memory budget on the real test run, and integration coverage.

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// gatePerf: the test suite must finish inside a wall-clock budget and a memory cap.
func gatePerf(dir string, files []srcFile) GateResult {
	id, name := "perf", "فحص الأداء والذاكرة (وقت وذاكرة الاختبارات)"
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || !strings.Contains(string(b), "node --test") {
		return na(id, name, "مشروع مش بيستخدم node --test")
	}
	start := time.Now()
	out, runErr, ran := run(dir, 4*time.Minute, "node", "--max-old-space-size=512", "--test")
	el := time.Since(start)
	if !ran {
		return na(id, name, "node مش منصب")
	}
	var f []Finding
	if runErr != nil && strings.Contains(out, "heap") || runErr != nil && strings.Contains(out, "memory") {
		f = append(f, Finding{"", 0, "الاختبارات عدّت حد الذاكرة (512MB). فيه تسريب أو استهلاك زيادة: " + firstLines(out, 3)})
	}
	if el > 2*time.Minute {
		f = append(f, Finding{"", 0, "الاختبارات خدت " + el.Round(time.Second).String() + " وأقصى وقت دقيقتين. فيه اختبار أو كود بطيء جدا"})
	}
	return done(id, name, f)
}

// gateIntegration: a server must have at least one test that actually hits it over HTTP.
func gateIntegration(dir string, files []srcFile) GateResult {
	id, name := "integration", "اختبارات تكامل فعلية على السيرفر"
	var server, hit bool
	for _, sf := range files {
		isJS := false
		for _, e := range []string{".js", ".mjs", ".cjs", ".ts"} {
			if sf.Ext == e {
				isJS = true
			}
		}
		if !isJS && sf.Ext != ".go" {
			continue
		}
		body := strings.Join(sf.Lines, "\n")
		if !sf.IsTest {
			if strings.Contains(body, ".listen(") || strings.Contains(body, "http.ListenAndServe") {
				server = true
			}
			continue
		}
		if strings.Contains(body, "supertest") || strings.Contains(body, "httptest") ||
			strings.Contains(body, "http.request") || strings.Contains(body, "fetch(\"http") ||
			strings.Contains(body, "fetch('http") || strings.Contains(body, "fetch(`http") ||
			strings.Contains(body, "127.0.0.1:") || strings.Contains(body, "localhost:") {
			hit = true
		}
	}
	if !server {
		return na(id, name, "مفيش سيرفر في المشروع")
	}
	var f []Finding
	if !hit {
		f = append(f, Finding{"", 0, "فيه سيرفر بس مفيش ولا اختبار بيضربه فعلا على HTTP. اكتب اختبار بيشغّل السيرفر ويطلب منه"})
	}
	return done(id, name, f)
}
