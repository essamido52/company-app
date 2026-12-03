package app

// Tests for Rafeeq owner registration. They build their own mux with httptest
// and never touch the mux in main.go, so they pass on any wiring.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// rafeeqTestMux builds a mux with only the endpoints under test.
func rafeeqTestMux(g *Gateway) *http.ServeMux {
	mux := http.NewServeMux()
	g.registerRafeeqOwnerAPI(mux)
	return mux
}

func postJSON(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "http://127.0.0.1"+path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRafeeqOwnerRegisterAndUnlock(t *testing.T) {
	g := testGW(t)

	// weak passwords refused (rules reused from owner.go)
	if _, err := g.registerRafeeqOwner("ahmed", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, err := g.registerRafeeqOwner("ahmed", "alllettersonly"); err == nil {
		t.Fatal("single-class password accepted")
	}

	d, err := g.registerRafeeqOwner("ahmed", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == "" {
		t.Fatal("registration returned empty Device ID")
	}

	// no phrase anywhere: registration returns no phrase, and the owner file
	// carries username + verifier + device binding only
	o, err := g.loadRafeeqOwner()
	if err != nil {
		t.Fatal("owner file not written:", err)
	}
	if o.Username != "ahmed" || o.Device != d.ID {
		t.Fatalf("owner file wrong: %+v (device %s)", o, d.ID)
	}

	// the token is in the encrypted store, never in plaintext on disk
	tok, err := g.loadRafeeqToken()
	if err != nil {
		t.Fatal("encrypted token not readable:", err)
	}
	if tok.Device != d.ID {
		t.Fatal("token not bound to this Device ID")
	}
	raw, err := os.ReadFile(g.rafeeqTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tok.Token) {
		t.Fatal("token stored in plaintext")
	}
	var plain map[string]any
	if json.Unmarshal(raw, &plain) == nil {
		t.Fatal("token file is plain JSON, expected ciphertext")
	}

	// double registration refused
	if _, err := g.registerRafeeqOwner("other", testPassword); err == nil {
		t.Fatal("second owner registration accepted")
	}
	// wrong password refused
	if _, err := g.unlockRafeeqOwner("Wr0ng!passw#rd"); err == nil {
		t.Fatal("wrong password accepted")
	}
	// correct password returns the token from the encrypted store
	got, err := g.unlockRafeeqOwner(testPassword)
	if err != nil {
		t.Fatal("correct password refused:", err)
	}
	if got != tok.Token {
		t.Fatal("unlock returned a different token than the encrypted store holds")
	}

	// device binding: a new Device ID (copied folder) breaks the binding
	if err := os.Remove(g.devicePath()); err != nil {
		t.Fatal(err)
	}
	if _, err := g.unlockRafeeqOwner(testPassword); err == nil || !strings.Contains(err.Error(), "جهاز تاني") {
		t.Fatal("token accepted on a different Device ID:", err)
	}
}

func TestRafeeqOwnerHTTPFlow(t *testing.T) {
	g := testGW(t)
	mux := rafeeqTestMux(g)

	// approval before registration refused
	rec := postJSON(t, mux, "/api/lock/approve", `{"code":"AAAA.BBBB"}`)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "سجل صاحب الجهاز الأول") {
		t.Fatal("approval without registered owner:", rec.Code, rec.Body.String())
	}

	// weak password over HTTP refused
	if rec := postJSON(t, mux, "/api/lock/owner/register", `{"username":"ahmed","password":"short"}`); rec.Code != 400 {
		t.Fatal("weak password accepted over HTTP:", rec.Code)
	}

	// register over HTTP
	rec = postJSON(t, mux, "/api/lock/owner/register", `{"username":"ahmed","password":"`+testPassword+`"}`)
	if rec.Code != 200 {
		t.Fatal("register failed:", rec.Code, rec.Body.String())
	}
	var regResp struct {
		Device string `json:"device"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &regResp); err != nil || regResp.Device == "" {
		t.Fatal("register response missing device:", rec.Body.String())
	}

	// status: registered, not yet approved
	req := httptest.NewRequest("GET", "http://127.0.0.1/api/lock/owner/status", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var st struct {
		Registered bool   `json:"registered"`
		Username   string `json:"username"`
		Device     string `json:"device"`
		Machine    string `json:"machine"`
		Approved   bool   `json:"approved"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Registered || st.Username != "ahmed" || st.Device != regResp.Device || st.Approved {
		t.Fatalf("bad status: %+v", st)
	}

	// bad code refused
	if rec := postJSON(t, mux, "/api/lock/approve", `{"code":"AAAA.BBBB"}`); rec.Code != 403 {
		t.Fatal("bad code accepted:", rec.Code)
	}

	// Zaynox side: sign an approval code for this Device ID + machine
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	old := ApprovalPubKey
	ApprovalPubKey = hex.EncodeToString(pub)
	defer func() { ApprovalPubKey = old }()
	payload := "rafeeq-approval|v1|" + st.Device + "|" + st.Machine
	sig := ed25519.Sign(priv, []byte(payload))
	code := base32.StdEncoding.EncodeToString([]byte(payload)) + "." + base32.StdEncoding.EncodeToString(sig)

	// the endpoint Zaynox calls
	rec = postJSON(t, mux, "/api/lock/approve", `{"code":"`+code+`"}`)
	if rec.Code != 200 {
		t.Fatal("valid Zaynox approval refused:", rec.Code, rec.Body.String())
	}
	if !g.rafeeqApproved() {
		t.Fatal("install not approved after Zaynox approval endpoint")
	}

	// unlock over HTTP returns the owner token
	rec = postJSON(t, mux, "/api/lock/owner/unlock", `{"password":"Wr0ng!passw#rd"}`)
	if rec.Code != 403 {
		t.Fatal("wrong password accepted over HTTP:", rec.Code)
	}
	rec = postJSON(t, mux, "/api/lock/owner/unlock", `{"password":"`+testPassword+`"}`)
	if rec.Code != 200 {
		t.Fatal("unlock failed:", rec.Code, rec.Body.String())
	}
	var un struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &un); err != nil || un.Token == "" {
		t.Fatal("unlock response missing token:", rec.Body.String())
	}
	tok, _ := g.loadRafeeqToken()
	if un.Token != tok.Token {
		t.Fatal("HTTP unlock token differs from encrypted store")
	}
}

func TestRafeeqOwnerEndpointsPassTheLockGate(t *testing.T) {
	g := testGW(t)
	// the registration endpoints must be reachable while the install is still
	// locked: wrap the mux in the existing gate and confirm /api/lock/ paths
	// pass while anything else stays blocked
	h := g.rafeeqGate(rafeeqTestMux(g))
	req := httptest.NewRequest("GET", "http://127.0.0.1/api/lock/owner/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatal("lock gate blocked owner status on a locked install:", rec.Code)
	}
	req = httptest.NewRequest("GET", "http://127.0.0.1/api/status", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("lock gate passed a non-lock path on a locked install:", rec.Code)
	}
}
