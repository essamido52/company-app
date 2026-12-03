package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// A version marked bad used to freeze auto-update forever with only a log line.
// The retry endpoint must clear the mark and leave the app able to try again.
func TestUpdateRetryClearsBadVersionMark(t *testing.T) {
	g := testGW(t)
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badVersionPath(g.P.Data()), []byte("native-win-32"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !g.isBadVersion("native-win-32") {
		t.Fatal("setup: version should be marked bad")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/update/retry", g.handleUpdateRetry)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("POST", "http://127.0.0.1:8787/api/update/retry", nil))
	if rec.Code != 200 {
		t.Fatalf("retry status %d body %s", rec.Code, rec.Body.String())
	}
	if g.isBadVersion("native-win-32") {
		t.Fatal("bad-version mark must be cleared so the updater can try again")
	}
	if _, err := os.Stat(badVersionPath(g.P.Data())); !os.IsNotExist(err) {
		t.Fatal("bad-version file must be removed")
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, localReq("GET", "http://127.0.0.1:8787/api/update/retry", nil))
	if rec.Code != 405 {
		t.Fatalf("GET must be refused, got %d", rec.Code)
	}
}
