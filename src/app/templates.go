package app

// C11: ready project templates (CLI, API, bot) copied with their files into a new
// project. Nothing is overwritten: a template only fills files that do not exist.

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
)

type scTemplate struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Files       map[string]string `json:"-"`
}

func scTemplates() []scTemplate {
	return []scTemplate{
		{
			ID:          "cli",
			Name:        "أداة سطر أوامر (CLI)",
			Description: "برنامج Go صغير بياخد أرجهومنتس وبيطبع نتيجة، مع اختبار.",
			Files: map[string]string{
				"main.go": `package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("استخدم: app <اسمك>")
		return
	}
	fmt.Println(greet(os.Args[1]))
}

func greet(name string) string {
	return "أهلا " + name
}
`,
				"main_test.go": `package main

import "testing"

func TestGreet(t *testing.T) {
	if got := greet("Mo"); got != "أهلا Mo" {
		t.Fatalf("greet = %q", got)
	}
}
`,
				"go.mod": "module cli\n\ngo 1.21\n",
				"README.md": `# أداة سطر أوامر

شغل: go run . اسمك
اختبار: go test ./...
`,
			},
		},
		{
			ID:          "api",
			Name:        "سيرفر API",
			Description: "سيرفر HTTP صغير فيه /health و /hello، مع اختبار للراوتس.",
			Files: map[string]string{
				"main.go": `package main

import (
	"encoding/json"
	"log"
	"net/http"
)

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if name == "" {
			name = "الدنيا"
		}
		json.NewEncoder(w).Encode(map[string]string{"hello": name})
	})
	return mux
}

func main() {
	log.Println("السيرفر على :8080")
	log.Fatal(http.ListenAndServe(":8080", newMux()))
}
`,
				"main_test.go": `package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if !strings.Contains(rec.Body.String(), "ok") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
`,
				"go.mod":    "module api\n\ngo 1.21\n",
				"README.md": "# API\n\nشغل: go run . ثم افتح http://localhost:8080/health\n",
			},
		},
		{
			ID:          "bot",
			Name:        "بوت ردود",
			Description: "بوت بياخد رسالة ويرد عليها بقواعد بسيطة، مع اختبار للردود.",
			Files: map[string]string{
				"main.go": `package main

import (
	"bufio"
	"fmt"
	"os"
)

func reply(in string) string {
	switch in {
	case "السلام عليكم":
		return "وعليكم السلام"
	case "مساعدة":
		return "اكتب أي حاجة وأنا هرد"
	default:
		return "وصلني: " + in
	}
}

func main() {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		fmt.Println(reply(sc.Text()))
	}
}
`,
				"main_test.go": `package main

import "testing"

func TestReply(t *testing.T) {
	if reply("السلام عليكم") != "وعليكم السلام" {
		t.Fatal("رد السلام غلط")
	}
	if reply("x") != "وصلني: x" {
		t.Fatal("الرد الافتراضي غلط")
	}
}
`,
				"go.mod":    "module bot\n\ngo 1.21\n",
				"README.md": "# بوت\n\nشغل: go run . واكتب رسايل.\n",
			},
		},
	}
}

func scFindTemplate(id string) (scTemplate, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, t := range scTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return scTemplate{}, false
}

type scTemplateWrite struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
	Reason  string `json:"reason,omitempty"`
}

// scApplyTemplate writes the template files under dir, never overwriting.
func scApplyTemplate(dir string, t scTemplate) ([]scTemplateWrite, error) {
	names := make([]string, 0, len(t.Files))
	for n := range t.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []scTemplateWrite
	for _, n := range names {
		full, err := scSafeRel(dir, n)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(full); err == nil {
			out = append(out, scTemplateWrite{Path: n, Created: false, Reason: "الملف موجود، سيبناه زي ما هو"})
			continue
		}
		if err := scWriteAtomic(full, []byte(t.Files[n]), 0o644); err != nil {
			return nil, err
		}
		out = append(out, scTemplateWrite{Path: n, Created: true})
	}
	return out, nil
}

func (g *Gateway) handleTemplates(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID          string   `json:"id"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Files       []string `json:"files"`
	}
	var rows []row
	for _, t := range scTemplates() {
		var files []string
		for n := range t.Files {
			files = append(files, n)
		}
		sort.Strings(files)
		rows = append(rows, row{t.ID, t.Name, t.Description, files})
	}
	jsonOut(w, map[string]any{"count": len(rows), "templates": rows})
}

func (g *Gateway) handleTemplateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Template string `json:"template"`
		Project  string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	t, ok := scFindTemplate(in.Template)
	if !ok {
		writeErr(w, 400, "القالب مش معروف، المتاح: cli, api, bot")
		return
	}
	dir, err := scProjectDir(g, in.Project)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 400, "مقدرتش أعمل فولدر المشروع")
		return
	}
	writes, err := scApplyTemplate(dir, t)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	created := 0
	for _, wr := range writes {
		if wr.Created {
			created++
		}
	}
	jsonOut(w, map[string]any{"ok": true, "template": t.ID, "project": in.Project, "created": created, "files": writes,
		"message": fmt.Sprintf("القالب %s اتحط في المشروع %s، اتعمل %d ملف", t.Name, in.Project, created)})
}
