package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestStreamEPromptCompress(t *testing.T) {
	in := "Be   helpful.\nBe helpful.\n\n\n\n-----\nSame line  \nsame line\nUse port 8080 here\nUse port 8080 here\n" +
		"```go\nfunc a() {\n\n\n}\nfunc a() {\n```\n    indented  code  line\n    indented  code  line\nlast   one\n\n"
	r := compressPrompt(in)
	if r.AfterBytes >= r.BeforeBytes || r.SavedPercent <= 0 || r.AfterBytes != len(r.Text) {
		t.Fatalf("%+v", r)
	}
	// lines with digits and code are kept, duplicates included
	if strings.Count(r.Text, "Use port 8080 here") != 2 || strings.Count(r.Text, "    indented  code  line") != 2 {
		t.Fatalf("protected lines changed:\n%s", r.Text)
	}
	if !strings.Contains(r.Text, "```go\nfunc a() {\n\n\n}\nfunc a() {\n```") {
		t.Fatalf("code block changed:\n%s", r.Text)
	}
	if strings.Count(strings.ToLower(r.Text), "be helpful") != 1 || strings.Contains(r.Text, "-----") || strings.Contains(r.Text, "   ") && !strings.Contains(r.Text, "    indented") {
		t.Fatalf("not compressed:\n%s", r.Text)
	}
	num := regexp.MustCompile(`\d+`)
	if strings.Join(num.FindAllString(in, -1), ",") != strings.Join(num.FindAllString(r.Text, -1), ",") {
		t.Fatal("numbers changed")
	}
	if again := compressPrompt(r.Text); again.Text != r.Text {
		t.Fatal("not idempotent")
	}
	if e := compressPrompt(""); e.Text != "" || e.SavedPercent != 0 {
		t.Fatal("empty")
	}
}

func TestStreamEPromptCompressHTTP(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerStreamE(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/promptcompress", strings.NewReader(`{"text":"a\na\n\n\n\nb"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"after_bytes":4`) {
		t.Fatal(rec.Code, rec.Body.String())
	}
	b, err := os.ReadFile(g.promptCompressPath())
	if err != nil || !strings.Contains(string(b), "before_bytes") {
		t.Fatal("not logged")
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/promptcompress", strings.NewReader(`{}`)))
	if rec.Code != 400 {
		t.Fatal(rec.Code)
	}
}
