package app

// قراءة أي ملف من الشجرة في تست: نهايات السطور مش جزء من المنتج.
// جيت على ويندوز بيسحب الملفات CRLF، وعلى لينكس LF. أي مقارنة بتعدي على سطر،
// أو أي قص بالحرف (strings.Index) على نص فيه سطر جديد، لازم تشوف نفس النص على
// الاتنين. عشان كده كل قراءة من الشجرة بتعدي من هنا.
//
// (z235: تست المواصفة المرجعية وقع على ويندوز لأن الـregex كان بيدوّر على
// "```text\n" والملف هناك "```text\r\n".)

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// normalizeRepoText بيحوّل أي نهاية سطر لـLF ويشيل BOM لو موجود.
func normalizeRepoText(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// readRepoText بيقرا ملف من الشجرة بنص موحّد، وبيوقف التست لو الملف مش موجود.
func readRepoText(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("مش قادر أقرا %s من الشجرة: %v", p, err)
	}
	return normalizeRepoText(string(b))
}
