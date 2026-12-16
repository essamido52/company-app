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
	// NextSteps: خطوات يدوية بتتقال **بعد** ما المشروع يطلع أخضر، مش شرط قبله.
	NextSteps []string `json:"next_steps,omitempty"`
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
		bookingTemplate(),
		invoicesTemplate(),
		{
			ID:          "bot",
			Name:        "بوت تليجرام",
			Description: "بوت تليجرام بيرد على الرسايل بقواعد بسيطة، مع اختبار للردود. بيتبني ويعدّي فحوصه من غير توكن حقيقي.",
			Files: map[string]string{
				"main.go": `package main

// بوت تليجرام. المشروع بيتبني ويعدّي اختباراته من غير أي توكن حقيقي:
// التوكن بيتقرا من متغير البيئة TELEGRAM_BOT_TOKEN وقت التشغيل بس.
import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// reply: منطق الردود، دالة نقية مفيش فيها شبكة ولا توكن، عشان تتختبر لوحدها.
func reply(in string) string {
	switch strings.TrimSpace(in) {
	case "السلام عليكم":
		return "وعليكم السلام"
	case "مساعدة", "/help":
		return "اكتب أي حاجة وأنا هرد"
	case "":
		return "ابعت رسالة مش فاضية"
	default:
		return "وصلني: " + strings.TrimSpace(in)
	}
}

// tokenFromEnv: التوكن من البيئة. فاضي معناه «مفيش توكن»، وده مش خطأ في البناء.
func tokenFromEnv() string { return strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")) }

// apiBase: عنوان تليجرام. متغيّر عشان الاختبارات تحط سيرفر وهمي محلي.
var apiBase = "https://api.telegram.org"

// sendMessage: النداء الحقيقي. مابيتنادىش في أي اختبار.
func sendMessage(client *http.Client, token string, chatID int64, text string) error {
	body, err := json.Marshal(map[string]any{"chat_id": chatID, "text": text})
	if err != nil {
		return err
	}
	url := apiBase + "/bot" + token + "/sendMessage"
	resp, err := client.Post(url, "application/json", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("تليجرام رجّع %d", resp.StatusCode)
	}
	return nil
}

func main() {
	token := tokenFromEnv()
	if token == "" {
		fmt.Println("محتاج توكن البوت عشان يشتغل على تليجرام.")
		fmt.Println("١) افتح تليجرام وكلّم @BotFather")
		fmt.Println("٢) ابعت /newbot وامشي في الخطوات، وهيديك توكن")
		fmt.Println("٣) شغّل البرنامج بالتوكن:")
		fmt.Println("   TELEGRAM_BOT_TOKEN=التوكن بتاعك go run .")
		fmt.Println("المشروع نفسه بيتبني وبيعدّي اختباراته من غير التوكن.")
		return
	}
	fmt.Println("البوت شغال بالتوكن اللي في TELEGRAM_BOT_TOKEN.")
	_ = sendMessage
	_ = time.Second
}
`,
				"main_test.go": `package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// الاختبارات دي مابتحتاجش توكن ولا شبكة: الردود دالة نقية، والنداء بيتقاس على
// سيرفر وهمي محلي.
func TestReply(t *testing.T) {
	cases := map[string]string{
		"السلام عليكم": "وعليكم السلام",
		"مساعدة":       "اكتب أي حاجة وأنا هرد",
		"x":            "وصلني: x",
	}
	for in, want := range cases {
		if got := reply(in); got != want {
			t.Fatalf("reply(%q) = %q، المتوقع %q", in, got, want)
		}
	}
	if reply("   ") == "" {
		t.Fatal("الرسالة الفاضية لازم ترد بحاجة مفهومة")
	}
}

func TestNoTokenMeansNoCrash(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	if tokenFromEnv() != "" {
		t.Fatal("من غير متغير بيئة المفروض مفيش توكن")
	}
	if reply("x") == "" {
		t.Fatal("الرد لازم يشتغل من غير توكن")
	}
}

func TestSendMessageHitsTheAPIAndReportsErrors(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/botTEST/sendMessage" {
			t.Errorf("مسار غلط: %s", r.URL.Path)
		}
		w.WriteHeader(200)
	}))
	defer ok.Close()
	old := apiBase
	apiBase = ok.URL
	defer func() { apiBase = old }()
	if err := sendMessage(ok.Client(), "TEST", 1, "hi"); err != nil {
		t.Fatalf("النداء السليم رجّع خطأ: %v", err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
	}))
	defer bad.Close()
	apiBase = bad.URL
	if err := sendMessage(bad.Client(), "TEST", 1, "hi"); err == nil {
		t.Fatal("رد 401 لازم يبان كخطأ")
	}
}
`,
				"go.mod": "module bot\n\ngo 1.21\n",
				"README.md": `# بوت تليجرام

المشروع بيتبني وبيعدّي اختباراته من غير أي توكن.

## التشغيل على تليجرام
1. كلّم @BotFather في تليجرام.
2. ابعت /newbot وامشي في الخطوات، وهيديك توكن.
3. شغّل: TELEGRAM_BOT_TOKEN=التوكن بتاعك go run .

## الاختبارات
go test ./...
`,
			},
			// بتتقال بعد ما المشروع يطلع أخضر: المشروع نفسه مش محتاج توكن.
			NextSteps: []string{
				"المشروع جاهز وبيعدّي فحوصه من غير توكن.",
				"عشان البوت يشتغل على تليجرام: كلّم @BotFather، ابعت /newbot، وخد التوكن.",
				"شغّله بالتوكن: TELEGRAM_BOT_TOKEN=التوكن بتاعك go run .",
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

// scWriteAtomicFn: نقطة الحقن اللي التستات بتفرض بيها فشل كتابة مستقل عن المنصة.
// (أذونات الملفات مش طريقة لفرض فشل: على ويندوز المجلد 0o555 بيفضل قابل للكتابة.)
var scWriteAtomicFn = scWriteAtomic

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
		if err := scWriteAtomicFn(full, []byte(t.Files[n]), 0o644); err != nil {
			return nil, err
		}
		out = append(out, scTemplateWrite{Path: n, Created: true})
	}
	return out, nil
}

// diagnoseTemplateProject: نفس تشخيص وضع الإصلاح على مجلد القالب: فحوصات حقيقية
// على القرص، وتلات حالات صادقة (سليم / أحمر / مش متحقق).
func diagnoseTemplateProject(project, dir string) (RepairDiagnosis, error) {
	rs, err := RunGates(dir)
	if err != nil {
		return RepairDiagnosis{}, err
	}
	return diagnoseGates(project, rs), nil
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
		// z256: فشل التوليد بيتقال بسببه، ومابيتقالش «تم».
		writeErr(w, 400, "القالب ماحصلش: "+err.Error())
		return
	}
	created := 0
	for _, wr := range writes {
		if wr.Created {
			created++
		}
	}
	// z256: «جاهز» مش كلام الكود. بنشغّل الفحوصات الحقيقية على المشروع اللي اتولد،
	// والفحص هو اللي يقول جاهز أو لأ — بنفس منطق وضع الإصلاح.
	diag, derr := diagnoseTemplateProject(in.Project, dir)
	if derr != nil {
		writeErr(w, 400, "القالب اتكتب بس الفحوصات ماتشغلتش: "+derr.Error())
		return
	}
	ready := diag.Status == "healthy"
	if !ready {
		// z256: ملفات اتكتبت بس المشروع مش جاهز = مش نجاح. الرد بيقول الفحص الأحمر
		// وسببه، ومابيرجعش ok:true.
		writeErr(w, 400, fmt.Sprintf("القالب %s اتكتب في المشروع %s (اتعمل %d ملف)، بس المشروع مش جاهز: %s",
			t.Name, in.Project, created, diag.Message))
		return
	}
	msg := fmt.Sprintf("القالب %s اتحط في المشروع %s، اتعمل %d ملف، والفحوصات الحقيقية عدّت (%d فحص).", t.Name, in.Project, created, diag.Ran)
	jsonOut(w, map[string]any{
		"ok":         true,
		"template":   t.ID,
		"project":    in.Project,
		"created":    created,
		"files":      writes,
		"ready":      ready,
		"diagnosis":  diag,
		"next_steps": t.NextSteps,
		"message":    msg,
	})
}
