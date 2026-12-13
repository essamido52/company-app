package app

// 214: المواصفة المرجعية (benchmark) اللي اتستخرجت من سكريبت Quzyrix لازم تكون
// مقروءة زي ما هي: 33 مرحلة، ونص كل مرحلة بالحرف (البصمة اللي جوه الملف بتتطابق
// مع النص اللي في البلوك)، وتحذير واضح إنها مرجع مش تعليمات.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func readBenchmark(t *testing.T) string {
	t.Helper()
	// الاختبار ممكن يتشغّل من مجلد الحزمة أو من جذر المستودع — بندوّر على
	// مجلد docs فوق مستويات، ومش بنفترض مسار واحد. القراءة موحّدة لنهايات
	// السطور (z235): على ويندوز الملف بيتسحب CRLF.
	cands := [][]string{
		{"..", "..", "docs", "BENCHMARK-PHASES.md"},
		{"..", "docs", "BENCHMARK-PHASES.md"},
		{"docs", "BENCHMARK-PHASES.md"},
	}
	var lastErr error
	for _, c := range cands {
		b, err := os.ReadFile(filepath.Join(c...))
		if err == nil {
			return normalizeRepoText(string(b))
		}
		lastErr = err
	}
	t.Fatalf("ملف المواصفة المرجعية مش موجود: %v", lastErr)
	return ""
}

func TestZ214BenchmarkSpecHasEveryPhaseVerbatim(t *testing.T) {
	checkBenchmarkDoc(t, readBenchmark(t))
}

// z235: جيت على ويندوز بيسحب الملف CRLF، والتست ده وقع هناك لأن الـregex كان
// بيدوّر على "```text\n". الفحوص بقت على نص موحّد، والحالة دي بتتأكد إن نفس
// الفحوص بتعدي على محتوى CRLF بالحرف.
func TestZ214BenchmarkSpecSurvivesCRLFCheckout(t *testing.T) {
	doc := readBenchmark(t)
	crlf := strings.ReplaceAll(doc, "\n", "\r\n")
	if !strings.Contains(crlf, "\r\n") {
		t.Fatal("التحويل لـCRLF ماحصلش")
	}
	checkBenchmarkDoc(t, crlf)
}

func checkBenchmarkDoc(t *testing.T, raw string) {
	t.Helper()
	doc := normalizeRepoText(raw)
	if !strings.Contains(doc, "مش تعليمات للبرنامج") {
		t.Fatal("الملف مش بيقول إنه مرجع للمقارنة مش تعليمات")
	}
	heads := regexp.MustCompile(`(?m)^## المرحلة (\d+)\s*$`).FindAllStringSubmatch(doc, -1)
	if len(heads) != 33 {
		t.Fatalf("عدد المراحل في الملف %d، والمطلوب 33", len(heads))
	}
	block := regexp.MustCompile("(?s)```text\r?\n(.*?)\r?\n```")
	fp := regexp.MustCompile("بصمة المرحلة:\\*\\* `([0-9a-f]{16})`")
	parts := regexp.MustCompile(`(?m)^## المرحلة \d+\s*$`).Split(doc, -1)[1:]
	if len(parts) != len(heads) {
		t.Fatalf("تقسيم المراحل مش متساوي: %d أقسام", len(parts))
	}
	for i, sec := range parts {
		num := heads[i][1]
		m := block.FindStringSubmatch(sec)
		if m == nil {
			t.Fatalf("المرحلة %s مالهاش نص", num)
		}
		body := m[1]
		if len([]rune(body)) < 200 {
			t.Fatalf("نص المرحلة %s قصير جدًا (%d حرف)", num, len([]rune(body)))
		}
		sum := sha256.Sum256([]byte(body))
		want := fp.FindStringSubmatch(sec)
		if want == nil {
			t.Fatalf("المرحلة %s مالهاش بصمة", num)
		}
		if got := hex.EncodeToString(sum[:])[:16]; got != want[1] {
			t.Fatalf("نص المرحلة %s اتغيّر: البصمة %s والمكتوب %s", num, got, want[1])
		}
	}
	// الفهرس بعدد المراحل نفسه، وأول مرحلة وآخر مرحلة مذكورين
	for _, want := range []string{"المرحلة 0 —", "المرحلة 32 —"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("الفهرس ناقص %q", want)
		}
	}
	n, _ := strconv.Atoi(heads[len(heads)-1][1])
	if n != 32 {
		t.Fatalf("آخر مرحلة %d، والمفروض 32", n)
	}
}

// 214: المواصفة بتتقري كخطة جاهزة — نفس شكل النقط اللي البرنامج بيقراه.
func TestZ214BenchmarkPhaseIsUsableAsAPlanItem(t *testing.T) {
	doc := readBenchmark(t)
	block := regexp.MustCompile("(?s)```text\n(.*?)\n```")
	parts := regexp.MustCompile(`(?m)^## المرحلة \d+\s*$`).Split(doc, -1)[1:]
	sec := parts[1] // المرحلة 1
	body := block.FindStringSubmatch(sec)[1]
	item := PlanItem{Num: 1, Phase: "المرحلة 1", Step: "1", Text: strings.TrimSpace(body)}
	if len([]rune(item.Text)) < 200 {
		t.Fatalf("نص المرحلة مش صالح كنقطة: %d حرف", len([]rune(item.Text)))
	}
	// نقطة جاهزة من المواصفة مش تأسيس: لازم تروح للموديل زي أي نقطة كود
	if scaffoldFilesFor(item.Text, t.TempDir()) != nil {
		t.Fatal("نقطة من المواصفة اتحسبت تأسيس واتكتبت من قالب")
	}
}
