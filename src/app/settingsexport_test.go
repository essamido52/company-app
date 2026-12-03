package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStreamD_SettingsExport(t *testing.T) {
	g := sdTestGW(t)
	g.settings.GatewayKeyEnc = "SECRETENC"
	g.settings.DiagTokenEnc = "TOKENENC"
	g.settings.GhSyncTokenEnc = "GHENC"
	g.settings.NightMode = true
	m := sdMux(g)
	_, o := sdDo(t, m, "GET", "/api/d/settings/export", nil)
	b, _ := json.Marshal(o)
	for _, bad := range []string{"SECRETENC", "TOKENENC", "GHENC", "enc"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("export leaks %q: %s", bad, b)
		}
	}
	if o["settings"].(map[string]any)["night_mode"] != true || o["includes_keys"] != false {
		t.Fatalf("%v", o)
	}
	// preview does not change anything
	in := map[string]any{"settings": map[string]any{"night_mode": false, "gateway_key_enc": "HACK", "debate_mode": true}}
	_, o = sdDo(t, m, "POST", "/api/d/settings/import", in)
	if o["applied"] != false || !g.settings.NightMode || g.settings.DebateMode {
		t.Fatalf("preview changed state: %v", o)
	}
	in["apply"] = true
	_, o = sdDo(t, m, "POST", "/api/d/settings/import", in)
	if o["applied"] != true || g.settings.NightMode || !g.settings.DebateMode {
		t.Fatalf("%v", o)
	}
	if g.settings.GatewayKeyEnc != "SECRETENC" {
		t.Fatal("import must never touch key fields")
	}
	var disk appSettings
	if readJSON(g.P.Settings(), &disk) != nil || !disk.DebateMode {
		t.Fatal("persisted")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/settings/import", map[string]any{"x": 1}); c != 400 {
		t.Fatal("bad file")
	}
}
