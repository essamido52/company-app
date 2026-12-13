package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 201: "/" مابقتش تخدم الصفحة القديمة. الواجهة النيتف هي الواجهة، واللي بيفتح
// المنفذ من المتصفح بيروح على صفحة المحادثة الحالية.
func TestZ201RootServesTheCurrentPageNotTheOldOne(t *testing.T) {
	g := testGW(t)
	h := g.Handler()

	w := httptest.NewRecorder()
	h.ServeHTTP(w, localReq("GET", "http://127.0.0.1/", nil))
	if w.Code != http.StatusFound {
		t.Fatalf("الجذر رجّع %d بدل تحويل", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/chat" {
		t.Fatalf("التحويل بيروح على %q بدل /chat", loc)
	}
	if body := w.Body.String(); strings.Contains(body, "<html") {
		t.Fatalf("الجذر لسه بيخدم صفحة HTML: %q", body[:80])
	}

	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, localReq("GET", "http://127.0.0.1/chat", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("صفحة المحادثة رجّعت %d", w2.Code)
	}
	if !strings.Contains(strings.ToLower(w2.Body.String()), "<html") {
		t.Fatalf("صفحة المحادثة مش HTML: %q", w2.Body.String()[:80])
	}

	// أي مسار تاني لسه 404 زي الأول
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, localReq("GET", "http://127.0.0.1/no-such-page", nil))
	if w3.Code != http.StatusNotFound {
		t.Fatalf("مسار غير موجود رجّع %d بدل 404", w3.Code)
	}
}
