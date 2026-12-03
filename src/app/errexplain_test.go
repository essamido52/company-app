package app

import "testing"

func TestStreamD_ErrExplain(t *testing.T) {
	cases := map[string]string{
		"HTTP 429 Too Many Requests":                "rate_limit",
		"Incorrect API key provided":                "bad_key",
		"model foo does not exist":                  "not_found",
		"This model's maximum context length is 8k": "context",
		"502 Bad Gateway":                           "server",
		"dial tcp: lookup x: no such host":          "network",
		"context deadline exceeded":                 "timeout",
		"insufficient credits":                      "billing",
	}
	for in, want := range cases {
		e, ok := sdExplainErr(in)
		if !ok || e.ID != want {
			t.Errorf("%q -> %q (%v) want %q", in, e.ID, ok, want)
		}
	}
	if _, ok := sdExplainErr("everything is fine"); ok {
		t.Fatal("no false match")
	}
	m := sdMux(sdTestGW(t))
	if _, o := sdDo(t, m, "GET", "/api/d/error-explain", nil); o["empty"] != true || o["library"] == nil {
		t.Fatal("empty shows library")
	}
	_, o := sdDo(t, m, "GET", "/api/d/error-explain?text=HTTP+429", nil)
	if o["match"].(map[string]any)["action"] == "" {
		t.Fatalf("%v", o)
	}
	if _, o := sdDo(t, m, "GET", "/api/d/error-explain?text=zzz", nil); o["hint"] == nil {
		t.Fatal("unknown error gets a neutral hint")
	}
}
