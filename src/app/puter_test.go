package app

// Bridge translation tests: the Puter free driver route must look like an ordinary
// OpenAI provider to the router and the probe.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakePuter(t *testing.T, handler func(req map[string]any) (int, string)) *Gateway {
	t.Helper()
	g := &Gateway{client: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/drivers/call") && !strings.HasSuffix(r.URL.Path, "/puterai/chat/models") {
			t.Fatalf("unexpected upstream URL %s", r.URL.Path)
		}
		var req map[string]any
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &req); err != nil {
				t.Fatalf("bad request json: %v", err)
			}
		}
		status, body := handler(req)
		return synthResp(status, []byte(body)), nil
	})}}
	return g
}

func TestPuterChatTranslatesToDriverCall(t *testing.T) {
	g := fakePuter(t, func(req map[string]any) (int, string) {
		if req["interface"] != "puter-chat-completion" || req["method"] != "complete" {
			t.Fatalf("wrong driver envelope: %v", req)
		}
		args, _ := req["args"].(map[string]any)
		if args["model"] != "gpt-5.4-nano" {
			t.Fatalf("model not passed through: %v", args)
		}
		if args["stream"] != false {
			t.Fatalf("stream must be forced off: %v", args)
		}
		return 200, `{"success":true,"result":{"message":{"role":"assistant","content":"تمام"}}}`
	})
	resp, err := g.puterChat(context.Background(), "tok", map[string]any{
		"model":      "gpt-5.4-nano",
		"max_tokens": 16.0,
		"messages":   []any{map[string]any{"role": "user", "content": "قول كلمة واحدة: تمام"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var o struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, &o); err != nil || len(o.Choices) != 1 || o.Choices[0].Message.Content != "تمام" {
		t.Fatalf("bad translated body: %s %v", b, err)
	}
}

func TestPuterChatMapsRateLimit(t *testing.T) {
	g := fakePuter(t, func(req map[string]any) (int, string) {
		return 200, `{"success":false,"error":{"code":"rate_limit_exceeded","message":"slow down"}}`
	})
	resp, err := g.puterChat(context.Background(), "tok", map[string]any{"model": "m", "messages": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 429 {
		t.Fatalf("rate limit must map to 429, got %d", resp.StatusCode)
	}
}

func TestPuterChatMapsSubscriptionRequired(t *testing.T) {
	g := fakePuter(t, func(req map[string]any) (int, string) {
		return 200, `{"success":false,"error":{"code":"subscription_required","message":"paid plan needed"}}`
	})
	resp, err := g.puterChat(context.Background(), "tok", map[string]any{"model": "m", "messages": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 402 {
		t.Fatalf("subscription error must map to 402, got %d", resp.StatusCode)
	}
}

func TestPuterTextArrayContent(t *testing.T) {
	r := json.RawMessage(`{"message":{"content":[{"text":"أهلا"},{"text":" بالعالم"}]}}`)
	if got := puterText(r); got != "أهلا بالعالم" {
		t.Fatalf("array content not joined: %q", got)
	}
}

func TestPuterModelsParsesList(t *testing.T) {
	g := fakePuter(t, func(req map[string]any) (int, string) {
		return 200, `{"models":["gpt-5.4-nano","claude-sonnet-4"]}`
	})
	ids, err := g.puterModels("tok")
	if err != nil || len(ids) != 2 {
		t.Fatalf("ids %v err %v", ids, err)
	}
}
