package app

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// z133: مشروع مجلده مش موجود مش حالة خطأ سيرفر — التصدير بينشئ المجلد ويكتب،
// ومستحيل يرجع 500 لحالة متوقعة.
func TestZ133ChatExportWithoutProjectFolder(t *testing.T) {
	g := testGW(t)
	dir := filepath.Join(g.P.Root, "projects", "ghost")
	os.RemoveAll(dir)
	w := httptest.NewRecorder()
	g.Handler().ServeHTTP(w, localReq("GET", "http://127.0.0.1/api/chat/export?project=ghost", nil))
	if w.Code == 500 {
		t.Fatalf("التصدير رجع 500 لمجلد مش موجود: %s", w.Body.String())
	}
	if w.Code != 200 {
		t.Fatalf("التصدير رجع %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "chat-export.md")); err != nil {
		t.Fatalf("الملف ماتكتبش: %v", err)
	}
}
