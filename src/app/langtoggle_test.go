package app

import "testing"

func TestStreamD_LangToggle(t *testing.T) {
	if len(sdStrings["ar"]) != len(sdStrings["en"]) {
		t.Fatal("tables differ in size")
	}
	for k := range sdStrings["ar"] {
		if sdStrings["en"][k] == "" {
			t.Fatalf("missing en key %s", k)
		}
	}
	g := sdTestGW(t)
	m := sdMux(g)
	_, o := sdDo(t, m, "GET", "/api/d/lang", nil)
	if o["lang"] != "ar" || o["dir"] != "rtl" {
		t.Fatal("default ar")
	}
	if c, _ := sdDo(t, m, "POST", "/api/d/lang/set", map[string]any{"lang": "fr"}); c != 400 {
		t.Fatal("invalid")
	}
	sdDo(t, m, "POST", "/api/d/lang/set", map[string]any{"lang": "en"})
	_, o = sdDo(t, m, "GET", "/api/d/lang", nil)
	if o["lang"] != "en" || o["dir"] != "ltr" || o["strings"].(map[string]any)["send"] != "Send" {
		t.Fatalf("%v", o)
	}
	_, o = sdDo(t, m, "GET", "/api/d/lang?lang=ar", nil)
	if o["lang"] != "ar" {
		t.Fatal("preview param")
	}
}
