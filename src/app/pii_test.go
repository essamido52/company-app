package app

import "testing"

func TestRedactPII(t *testing.T) {
	cases := []struct{ in, want string }{
		{"mail me at ahmed@gmail.com please", "mail me at [بريد محذوف] please"},
		{"my card is 4111 1111 1111 1111 ok", "my card is [بطاقة محذوفة]ok"},
		{"call +20 101 234 5678 now", "call +[رقم محذوف] now"},
		{"server at 192.168.1.50 down", "server at [عنوان محذوف] down"},
		{"localhost 127.0.0.1 stays", "localhost 127.0.0.1 stays"},
		{"hello world", "hello world"},
	}
	for _, c := range cases {
		if got, _ := redactPII(c.in); got != c.want {
			t.Errorf("redactPII(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRedactRequestPII(t *testing.T) {
	req := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": "email me at a@b.com"},
	}}
	if !redactRequestPII(req) {
		t.Fatal("must report redaction")
	}
	got := req["messages"].([]any)[0].(map[string]any)["content"]
	if got != "email me at [بريد محذوف]" {
		t.Fatalf("got %q", got)
	}
	req2 := map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	if redactRequestPII(req2) {
		t.Fatal("clean request must report no redaction")
	}
}
