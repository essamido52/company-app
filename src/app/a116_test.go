package app

import (
	"strings"
	"testing"
)

func TestPrivacyInfoNamesLanguagesAndEveryOutboundConnection(t *testing.T) {
	g := testGW(t)
	code, out := a63Call(t, g, (*Gateway).registerPrivacyInfo, "GET", "/api/privacy-info", "")
	if code != 200 || out["ok"] != true {
		t.Fatalf("%d %v", code, out)
	}
	langs := out["languages"].([]any)
	if len(langs) != 3 {
		t.Fatalf("languages: %v", langs)
	}
	var all string
	for _, o := range out["outbound"].([]any) {
		m := o.(map[string]any)
		all += m["to"].(string) + " "
	}
	for _, want := range []string{"GitHub", "Pollinations", "المزودين"} {
		if !strings.Contains(all, want) {
			t.Errorf("outbound list lacks %s: %s", want, all)
		}
	}
	// the language list must match what the code really accepts
	for _, l := range []string{"go", "python", "node"} {
		if !langRe.MatchString(l) {
			t.Errorf("langRe does not accept %s", l)
		}
	}
	b := []byte(readRepoText(t, "ui", "index.html"))
	if !strings.Contains(string(b), "/api/privacy-info") || !strings.Contains(string(b), `id="privc"`) {
		t.Fatal("the settings page must show the card")
	}
}
