package app

// Protocol adapters: let any AI tool talk to the gateway in its own wire format.
// Inbound (client -> gateway): OpenAI chat completions (native), OpenAI responses,
// Anthropic messages, Gemini generateContent, Ollama chat/generate. Each adapter
// parses the client shape into the internal OpenAI-shaped request, reuses the same
// routing/failover/rules pipeline, then encodes the answer back in the client shape.
// Outbound (gateway -> provider): OpenAI-compatible (default) and the Puter driver
// bridge. New adapters plug into inboundAdapters / the outbound branch in Proxy.
//
// Honest coverage: any tool that speaks OpenAI chat/completions (vLLM, LiteLLM,
// most gateways) works unchanged. Anthropic/Gemini/Ollama/Responses are translated
// for non-streaming requests; streaming clients get well-formed SSE in their own
// format, aggregated from one upstream answer (the upstream itself answers
// non-streamed through the bridge).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// wireAdapter converts one client protocol to the internal OpenAI chat shape.
type wireAdapter struct {
	match  func(r *http.Request) bool
	parse  func(body []byte, r *http.Request) (openai map[string]any, err error)
	encode func(w http.ResponseWriter, status int, body []byte, stream bool)
}

func textOf(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, p := range c {
			if m, ok := p.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return ""
}

// anthropicAdapter translates the Anthropic messages API.
var anthropicAdapter = wireAdapter{
	match: func(r *http.Request) bool { return r.URL.Path == "/v1/messages" && r.Method == "POST" },
	parse: func(body []byte, _ *http.Request) (map[string]any, error) {
		var in struct {
			Model     string           `json:"model"`
			System    json.RawMessage  `json:"system"`
			Messages  []map[string]any `json:"messages"`
			MaxTokens float64          `json:"max_tokens"`
			Stream    bool             `json:"stream"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		var msgs []map[string]string
		var sys string
		_ = json.Unmarshal(in.System, &sys)
		if sys == "" {
			var blocks []map[string]any
			if json.Unmarshal(in.System, &blocks) == nil {
				sys = textOf(blocks)
			}
		}
		if sys != "" {
			msgs = append(msgs, map[string]string{"role": "system", "content": sys})
		}
		for _, m := range in.Messages {
			role, _ := m["role"].(string)
			msgs = append(msgs, map[string]string{"role": role, "content": textOf(m["content"])})
		}
		out := map[string]any{"model": in.Model, "messages": msgs}
		if in.MaxTokens > 0 {
			out["max_tokens"] = in.MaxTokens
		}
		return out, nil
	},
	encode: func(w http.ResponseWriter, status int, body []byte, stream bool) {
		var o struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct{ Content string } `json:"message"`
			} `json:"choices"`
		}
		if status != 200 || json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		text := o.Choices[0].Message.Content
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_gw\",\"type\":\"message\",\"role\":\"assistant\",\"model\":%q,\"content\":[],\"stop_reason\":null}}\n\n", o.Model)
			fmt.Fprintf(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
			streamChunks(w, text)
			fmt.Fprintf(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
			fmt.Fprintf(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\n")
			fmt.Fprintf(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			return
		}
		out, _ := json.Marshal(map[string]any{
			"id": "msg_gw", "type": "message", "role": "assistant", "model": o.Model,
			"content":     []map[string]any{{"type": "text", "text": text}},
			"stop_reason": "end_turn",
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(out)
	},
}

// geminiAdapter translates the Gemini generateContent API.
var geminiAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/v1beta/models/") && strings.HasSuffix(r.URL.Path, ":generateContent") && r.Method == "POST"
	},
	parse: func(body []byte, r *http.Request) (map[string]any, error) {
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1beta/models/"), ":generateContent")
		var in struct {
			SystemInstruction *struct {
				Parts []map[string]any `json:"parts"`
			} `json:"systemInstruction"`
			Contents []struct {
				Role  string           `json:"role"`
				Parts []map[string]any `json:"parts"`
			} `json:"contents"`
			GenerationConfig *struct {
				MaxOutputTokens float64 `json:"maxOutputTokens"`
			} `json:"generationConfig"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		var msgs []map[string]string
		if in.SystemInstruction != nil {
			msgs = append(msgs, map[string]string{"role": "system", "content": textOf(in.SystemInstruction.Parts)})
		}
		for _, c := range in.Contents {
			role := "user"
			if c.Role == "model" {
				role = "assistant"
			}
			msgs = append(msgs, map[string]string{"role": role, "content": textOf(c.Parts)})
		}
		out := map[string]any{"model": model, "messages": msgs}
		if in.GenerationConfig != nil && in.GenerationConfig.MaxOutputTokens > 0 {
			out["max_tokens"] = in.GenerationConfig.MaxOutputTokens
		}
		return out, nil
	},
	encode: func(w http.ResponseWriter, status int, body []byte, stream bool) {
		var o struct {
			Choices []struct {
				Message struct{ Content string } `json:"message"`
			} `json:"choices"`
		}
		if status != 200 || json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		resp, _ := json.Marshal(map[string]any{
			"candidates": []map[string]any{{
				"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": o.Choices[0].Message.Content}}},
				"finishReason": "STOP",
			}},
		})
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			fmt.Fprintf(w, "data: %s\n\n", resp)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(resp)
	},
}

// streamChunks writes a finished reply as a series of small deltas, so the text appears
// as it is written instead of landing all at once. One chunk of 350 characters reads to
// the owner as "the program froze, then printed".
func streamChunks(w http.ResponseWriter, text string) {
	fl, _ := w.(http.Flusher)
	for _, part := range splitForStream(text, 24) {
		d, _ := json.Marshal(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": part}})
		fmt.Fprintf(w, "event: content_block_delta\ndata: %s\n\n", d)
		if fl != nil {
			fl.Flush()
		}
		time.Sleep(12 * time.Millisecond)
	}
}

// splitForStream cuts a reply into pieces of at most n runes.
func splitForStream(s string, n int) []string {
	var out []string
	r := []rune(s)
	for len(r) > 0 {
		k := n
		if k > len(r) {
			k = len(r)
		}
		out = append(out, string(r[:k]))
		r = r[k:]
	}
	return out
}

// ollamaAdapter translates the Ollama chat/generate API.
var ollamaAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return (r.URL.Path == "/api/chat" || r.URL.Path == "/api/generate") && r.Method == "POST"
	},
	parse: func(body []byte, r *http.Request) (map[string]any, error) {
		var in struct {
			Model    string           `json:"model"`
			Messages []map[string]any `json:"messages"`
			Prompt   string           `json:"prompt"`
			Options  *struct {
				NumPredict float64 `json:"num_predict"`
			} `json:"options"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		var msgs []map[string]string
		for _, m := range in.Messages {
			role, _ := m["role"].(string)
			msgs = append(msgs, map[string]string{"role": role, "content": textOf(m["content"])})
		}
		if len(msgs) == 0 && in.Prompt != "" {
			msgs = append(msgs, map[string]string{"role": "user", "content": in.Prompt})
		}
		out := map[string]any{"model": in.Model, "messages": msgs}
		if in.Options != nil && in.Options.NumPredict > 0 {
			out["max_tokens"] = in.Options.NumPredict
		}
		return out, nil
	},
	encode: func(w http.ResponseWriter, status int, body []byte, stream bool) {
		var o struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if status != 200 || json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(200)
		line, _ := json.Marshal(map[string]any{
			"model": o.Model, "created_at": time.Now().UTC().Format(time.RFC3339),
			"message": map[string]any{"role": "assistant", "content": o.Choices[0].Message.Content},
			"done":    true,
		})
		w.Write(append(line, '\n'))
	},
}

// responsesAdapter translates the OpenAI responses API.
var responsesAdapter = wireAdapter{
	match: func(r *http.Request) bool { return r.URL.Path == "/v1/responses" && r.Method == "POST" },
	parse: func(body []byte, _ *http.Request) (map[string]any, error) {
		var in struct {
			Model         string          `json:"model"`
			Instructions  string          `json:"instructions"`
			Input         json.RawMessage `json:"input"`
			MaxOutputToks float64         `json:"max_output_tokens"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		var msgs []map[string]string
		if in.Instructions != "" {
			msgs = append(msgs, map[string]string{"role": "system", "content": in.Instructions})
		}
		var s string
		if json.Unmarshal(in.Input, &s) == nil {
			msgs = append(msgs, map[string]string{"role": "user", "content": s})
		} else {
			var arr []map[string]any
			if json.Unmarshal(in.Input, &arr) == nil {
				for _, m := range arr {
					role, _ := m["role"].(string)
					if role == "" {
						role = "user"
					}
					msgs = append(msgs, map[string]string{"role": role, "content": textOf(m["content"])})
				}
			}
		}
		out := map[string]any{"model": in.Model, "messages": msgs}
		if in.MaxOutputToks > 0 {
			out["max_tokens"] = in.MaxOutputToks
		}
		return out, nil
	},
	encode: func(w http.ResponseWriter, status int, body []byte, stream bool) {
		var o struct {
			Choices []struct {
				Message struct{ Content string } `json:"message"`
			} `json:"choices"`
		}
		if status != 200 || json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		out, _ := json.Marshal(map[string]any{
			"id": "resp_gw", "object": "response", "status": "completed",
			"output": []map[string]any{{
				"type":    "message",
				"role":    "assistant",
				"content": []map[string]any{{"type": "output_text", "text": o.Choices[0].Message.Content}},
			}},
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(out)
	},
}

var inboundAdapters = []wireAdapter{anthropicAdapter, geminiAdapter, ollamaAdapter, responsesAdapter}

// bodyRecorder captures what Proxy would have answered.
type bodyRecorder struct {
	header http.Header
	status int
	buf    bytes.Buffer
}

func (r *bodyRecorder) Header() http.Header { return r.header }
func (r *bodyRecorder) WriteHeader(s int)   { r.status = s }
func (r *bodyRecorder) Write(b []byte) (int, error) {
	return r.buf.Write(b)
}
func (r *bodyRecorder) Flush() {}

// registerProtocols mounts every non-OpenAI client adapter on the mux. Requests
// are translated to the OpenAI chat shape, routed through the same Proxy pipeline
// (rules, PII redaction, cache, failover), then encoded back.
func (g *Gateway) registerProtocols(mux *http.ServeMux) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		var ad *wireAdapter
		for i := range inboundAdapters {
			if inboundAdapters[i].match(r) {
				ad = &inboundAdapters[i]
				break
			}
		}
		if ad == nil {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil {
			writeErr(w, 400, "قراءة الطلب فشلت")
			return
		}
		openaiReq, err := ad.parse(body, r)
		if err != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		var in struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(body, &in)
		nb, _ := json.Marshal(openaiReq)
		rec := &bodyRecorder{header: http.Header{}, status: 200}
		r2, _ := http.NewRequestWithContext(r.Context(), "POST", "/v1/chat/completions", bytes.NewReader(nb))
		r2.Header = r.Header.Clone()
		g.Proxy(rec, r2)
		ad.encode(w, rec.status, rec.buf.Bytes(), in.Stream)
	}
	for _, p := range []string{"/v1/messages", "/v1beta/models/", "/api/chat", "/api/generate", "/v1/responses", "/openai/deployments/", "/v1/chat", "/v2/chat", "/generate", "/completion", "/v1/projects/"} {
		mux.HandleFunc(p, handler)
	}
}
