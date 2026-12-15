package app

// z258: قاعدة الترتيب — اللي المستخدم بيقراه بيتكتب **قبل** الحالة النهائية، مش بعدها.
//
// العيب اللي اتكشف على ويندوز: الحالة بقت «خلص» وسطر التقرير النهائي لسه ما اتكتبش،
// فمستخدم على جهاز بطيء يشوف «خلص» ومفيش تقرير. الحارس ده بيمنع الشكل ده من الرجوع:
// أي تحويل لحالة نهائية (done / failed / stopped) والسطر اللي بعده على طول
// `e.emit(` = فشل.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZ258TerminalStatusIsNeverWrittenBeforeTheUserFacingLine(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	var bad []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !(strings.Contains(l, `s.Status = "done"`) || strings.Contains(l, `s.Status = "failed"`) ||
				strings.Contains(l, `s.Status = "stopped"`)) {
				continue
			}
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				next := strings.TrimSpace(lines[j])
				if next == "" || next == "}" || next == "})" {
					continue
				}
				if strings.HasPrefix(next, "e.emit(") {
					bad = append(bad, f+":"+itoa(j+1)+" — الحالة النهائية اتكتبت قبل السطر اللي المستخدم بيقراه")
				}
				break
			}
		}
	}
	if len(bad) > 0 {
		t.Fatalf("الحالة النهائية بتتكتب قبل السطر اللي المستخدم بيقراه:\n%s", strings.Join(bad, "\n"))
	}
}

// z258: والعكس كمان: كل تحويل لحالة نهائية لازم يكون **مسبوق** بسطر emit قريب منه،
// يعني مفيش حالة نهائية بتتكتب من غير ما المستخدم يقرا حاجة.
func TestZ258TerminalStatusAlwaysFollowsAnEmit(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	var bad []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.Split(string(b), "\n")
		for i, l := range lines {
			if !(strings.Contains(l, `s.Status = "done"`) || strings.Contains(l, `s.Status = "failed"`) ||
				strings.Contains(l, `s.Status = "stopped"`)) {
				continue
			}
			found := false
			for j := i - 1; j >= 0 && j >= i-6; j-- {
				if strings.Contains(lines[j], "e.emit(") {
					found = true
					break
				}
			}
			if !found {
				bad = append(bad, f+":"+itoa(i+1)+" — حالة نهائية من غير سطر بيقراه المستخدم قبلها")
			}
		}
	}
	if len(bad) > 0 {
		t.Fatalf("حالات نهائية بتتكتب من غير كلام للمستخدم:\n%s", strings.Join(bad, "\n"))
	}
}
