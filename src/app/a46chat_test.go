package app

// 46: the part inside the chat. The company has to speak up while it answers, and every hint
// must come from something real: the owner's own words or the project's files.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatHintsNameWhatTheOwnerSaidAndTheReplySkipped(t *testing.T) {
	h := chatHints(t.TempDir(), "هبعتلك الفاتورة بكرة وهجهز الميزانية", "تمام، خلصت الصفحة")
	if len(h) == 0 {
		t.Fatal("كلامه فيه حاجات وعد بيها والرد ما جابهاش، لازم تتقال")
	}
	var joined string
	for _, x := range h {
		joined += x.Text + " | " + x.Trace + "\n"
	}
	if !strings.Contains(joined, "الفاتورة") || !strings.Contains(joined, "الميزانية") {
		t.Fatalf("لازم يسمّي اللي فاته: %s", joined)
	}
	for _, x := range h {
		if x.Trace == "" {
			t.Fatalf("كل تلميح لازم يقول مصدره: %+v", x)
		}
	}
}

func TestChatHintsComeFromTheProjectFilesNotFromAModel(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"axios":"^1.0.0","lodash":"^4"}}`), 0o644)
	h := chatHints(dir, "اعمل الصفحة", "خلصت")
	kinds := map[string]bool{}
	for _, x := range h {
		kinds[x.Kind] = true
	}
	if !kinds["forgot"] && !kinds["idea"] {
		t.Fatalf("المشروع ناقصه حاجات وكان لازم تتقال: %+v", h)
	}
	if !kinds["result"] {
		t.Fatalf("النتيجة لحد دلوقتي لازم تتقال من عدّ الملفات: %+v", h)
	}
	if !kinds["swap"] {
		t.Fatalf("فيه axios وlodash متسجلين، لازم يقترح بديل أحسن: %+v", h)
	}
	for _, x := range h {
		if strings.Contains(x.Text, "ممكن نبدل") && x.Trace != "package.json" {
			t.Fatalf("الاقتراح لازم يقول إنه من ملف الحزم: %+v", x)
		}
	}
}

func TestChatHintsStayQuietWhenThereIsNothingToSay(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("# مشروع\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte("# مواصفات\n"), 0o644)
	for _, x := range chatHints(dir, "تمام", "تمام") {
		if x.Kind == "swap" || x.Kind == "idea" {
			t.Fatalf("مفيش حاجة تستاهل تتقال، ومفيش اختراع: %+v", x)
		}
	}
}

func TestTheChatReplyCarriesItsHints(t *testing.T) {
	setHome(t, t.TempDir())
	g, _ := planGW(t, func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		return "خلصت الصفحة", "m", nil
	})
	w := call(g, "/api/chat/send", map[string]string{"project": "pp", "text": "هبعتلك الفاتورة بكرة"})
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, `"hints"`) || !strings.Contains(body, "الفاتورة") {
		t.Fatalf("الرد لازم يطلع ومعاه اللي فاته: %s", body)
	}
}

func TestThePageShowsTheHintsUnderTheReply(t *testing.T) {
	page := uiIndex(t)
	if !strings.Contains(page, "function hintShow(") || !strings.Contains(page, "r.hints") {
		t.Fatalf("الصفحة لازم تعرض التلميحات اللي الرد بيجي بيها")
	}
	for _, k := range []string{"فاتك", "النتيجة", "فكرة", "ممكن نبدل"} {
		if !strings.Contains(page, k) {
			t.Errorf("لازم النوع ده يظهر باسمه: %s", k)
		}
	}
}
