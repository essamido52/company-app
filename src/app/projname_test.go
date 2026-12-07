package app

// اسم المشروع بيبقى اسم فولدر على قرص المستخدم. العربي مسموح زي الإنجليزي،
// والرفض بس للي بيكسر اسم الفولدر: الفواصل والأسماء المحجوزة والنقطة أو المسافة
// في الآخر. التست ده بيمسك الاتنين: القاعدة نفسها، وإن مشروع باسم عربي بيعمل
// فولدر وبيشتغل في الشات فعلاً.

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectNameRule(t *testing.T) {
	good := []string{
		"متجر الأدوات",
		"متجر",
		"my-project",
		"my_project",
		"My Project 2",
		"v1.2",
		"مشروع 2026",
		"متجر-الأدوات_2",
	}
	for _, n := range good {
		if !validProjectName(n) {
			t.Fatalf("اسم مفروض ينفع اترفض: %q", n)
		}
	}
	bad := []string{
		"",
		"   ",
		"a/b",
		"a\\b",
		"a:b",
		"a*b",
		"a?b",
		`a"b`,
		"a<b",
		"a>b",
		"a|b",
		"اسم.",
		"اسم ",
		"CON",
		"con",
		"NUL",
		"COM1",
		"LPT9",
		"con.txt",
		strings.Repeat("ا", 65),
		"tab\there",
	}
	for _, n := range bad {
		if validProjectName(n) {
			t.Fatalf("اسم مفروض يترفض اتقبل: %q", n)
		}
	}
}

func getPath(g *Gateway, path string) *httptest.ResponseRecorder {
	r := localReq("GET", "http://127.0.0.1"+path, nil)
	r.Header.Set("X-Owner-Token", g.ownerToken)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, r)
	return w
}

// مشروع باسم عربي: الفولدر يتعمل، والاسم يرجع في القايمة، والشات يقبله.
func TestArabicProjectNameWorksEndToEnd(t *testing.T) {
	root := t.TempDir()
	g, err := newTestGateway(t, root)
	if err != nil {
		t.Fatal(err)
	}

	name := "متجر الأدوات"
	if w := call(g, "/api/projects/create", map[string]string{"Name": name}); w.Code != 200 {
		t.Fatalf("إنشاء مشروع عربي فشل: %d %s", w.Code, w.Body.String())
	}
	dir := filepath.Join(root, "projects", name)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("الفولدر مااتعملش: %v", err)
	}

	// الاسم بيظهر في القايمة زي ما هو
	w := getPath(g, "/api/projects")
	if w.Code != 200 {
		t.Fatalf("قايمة المشاريع فشلت: %d", w.Code)
	}
	var list []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("قايمة المشاريع مش JSON: %v (%s)", err, w.Body.String())
	}
	found := false
	for _, p := range list {
		if p.Name == name {
			found = true
		}
	}
	if !found {
		t.Fatalf("الاسم مش في قايمة المشاريع: %s", w.Body.String())
	}

	// الشات بيقبل الاسم (بيدخل في البودي، مش في المسار). الرد نفسه محتاج مزود،
	// فاللي بنقيسه هنا إن الرسالة اتسجلت في محادثة المشروع العربي.
	w = call(g, "/api/chat/send", map[string]string{"Project": name, "Text": "ابدأ"})
	if w.Code == 400 {
		t.Fatalf("الشات رفض اسم المشروع العربي: %d %s", w.Code, w.Body.String())
	}

	// والقراءة بالاسم من الاستعلام (زي ما الواجهة بتعمل بعد الترميز)
	h := getPath(g, "/api/chat/history?project="+url.QueryEscape(name))
	if h.Code != 200 {
		t.Fatalf("تاريخ الشات بالاسم العربي فشل: %d %s", h.Code, h.Body.String())
	}
	if !strings.Contains(h.Body.String(), "ابدأ") {
		t.Fatalf("رسالة الشات ماتسجلتش تحت الاسم العربي: %s", h.Body.String())
	}

	// والاسم المرفوض بيترفض من السيرفر كمان، مش من الواجهة بس
	for _, bad := range []string{"a/b", "CON", "اسم."} {
		if w := call(g, "/api/projects/create", map[string]string{"Name": bad}); w.Code == 200 {
			t.Fatalf("السيرفر قبل اسم مرفوض: %q", bad)
		}
	}
}
