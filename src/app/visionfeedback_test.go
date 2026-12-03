package app

import (
	"context"
	"strings"
	"testing"
)

func TestStreamCVisionUnconfiguredIsNeutral(t *testing.T) {
	g := testGW(t)
	cfg := g.scVisionCfg()
	if cfg.Enabled || cfg.Model != "" {
		t.Fatalf("vision must start unconfigured: %+v", cfg)
	}
	res := scVisionCompare(context.Background(), g, cfg, "/does/not/exist.png", "")
	if res.OK {
		t.Fatal("comparison must not run without a vision model")
	}
	if !strings.Contains(res.Hint, "vision") {
		t.Fatalf("hint = %q", res.Hint)
	}
	code, out := scGet(t, g, "/api/vision/compare")
	if code != 200 {
		t.Fatalf("code = %d", code)
	}
	if out["hint"] == nil {
		t.Fatal("GET should explain that nothing is configured")
	}
}

func TestStreamCVisionBodyHasDataURL(t *testing.T) {
	body, err := scVisionBody("vision-model", "image/png", []byte{0x89, 0x50}, "قارن الشكل")
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	if !strings.Contains(s, "data:image/png;base64,") {
		t.Fatalf("no data url in body: %s", s)
	}
	if !strings.Contains(s, "قارن الشكل") {
		t.Fatalf("question missing: %s", s)
	}
	if _, err := scVisionBody("", "image/png", []byte{1}, ""); err == nil {
		t.Fatal("an empty model must be refused")
	}
}

func TestStreamCVisionMime(t *testing.T) {
	cases := map[string]string{"a.png": "image/png", "b.JPG": "image/jpeg", "c.webp": "image/webp", "d.unknown": "image/png"}
	for name, want := range cases {
		if got := scImageMime(name); got != want {
			t.Fatalf("%s -> %s, want %s", name, got, want)
		}
	}
}
