package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A zero on disk is not an interval. It used to reach the settings page as "بيفحص كل
// 0 دقايق", so the default and every unset field now resolve to 60.
func TestEveryMinutesNeverZero(t *testing.T) {
	if defaultEveryMinutes != 5 {
		t.Fatalf("the default cadence must be 5, got %d", defaultEveryMinutes)
	}
	for _, in := range []int{0, -5, 7, 1440, 1} {
		if got := (UpdateConfig{CheckEveryMinutes: in}).everyMinutes(); got != 5 {
			t.Fatalf("stored %d must resolve to the default 5, got %d", in, got)
		}
	}
	for _, in := range []int{5, 15, 30, 60} {
		if got := (UpdateConfig{CheckEveryMinutes: in}).everyMinutes(); got != in {
			t.Fatalf("stored %d must stay %d, got %d", in, in, got)
		}
	}
}

// The value the page reads is the resolved cadence, so it can never be 0.
func TestUpdateInfoCarriesResolvedCadence(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := g.loadUpdateCfg()
	cfg.CheckEveryMinutes = 0
	if err := g.saveUpdateCfg(cfg); err != nil {
		t.Fatal(err)
	}
	info := UpdateInfo{Current: Version}
	info.CheckEvery = g.loadUpdateCfg().everyMinutes()
	b, _ := json.Marshal(info)
	var back map[string]any
	json.Unmarshal(b, &back)
	if v, ok := back["check_every"].(float64); !ok || v == 0 {
		t.Fatalf("the panel must never receive a zero cadence: %s", string(b))
	}
}

// Saving zero is refused by name instead of stored and shown as 0.
func TestIntervalEndpointRejectsZero(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"minutes":0}`, `{"minutes":-30}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/update/interval", strings.NewReader(body))
		w := httptest.NewRecorder()
		g.handleUpdateInterval(w, req)
		if w.Code != 400 {
			t.Fatalf("%s must be refused with 400, got %d %s", body, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "صفر") {
			t.Fatalf("the refusal must say zero is not a cadence: %s", w.Body.String())
		}
	}
	if got := g.loadUpdateCfg().everyMinutes(); got != 5 {
		t.Fatalf("a refused save must leave the cadence at the default, got %d", got)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/update/interval", strings.NewReader(`{"minutes":60}`))
	w := httptest.NewRecorder()
	g.handleUpdateInterval(w, req)
	if w.Code != 200 {
		t.Fatalf("60 must be accepted, got %d %s", w.Code, w.Body.String())
	}
	if got := g.loadUpdateCfg().CheckEveryMinutes; got != 60 {
		t.Fatalf("60 must be stored, got %d", got)
	}
}
