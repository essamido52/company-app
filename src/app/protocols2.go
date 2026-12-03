package app

// More inbound protocol adapters (handoff8): Azure OpenAI, Vertex AI,
// Cohere v1/v2 chat, HuggingFace TGI, llama.cpp. Each translates the client
// wire shape into the internal OpenAI chat request and the answer back.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// azureAdapter: Azure OpenAI is already the OpenAI chat shape; only the path
// carries the deployment name and the key comes as api-key instead of Bearer.
var azureAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/openai/deployments/") && strings.HasSuffix(r.URL.Path, "/chat/completions") && r.Method == "POST"
	},
	parse: func(body []byte, r *http.Request) (map[string]any, error) {
		var in map[string]any
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		model := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/openai/deployments/"), "/chat/completions")
		in["model"] = model
		return in, nil
	},
	encode: passthroughEncode,
}

// vertexAdapter: Vertex AI generateContent is the Gemini wire shape on a
// different path (/v1/projects/.../models/{m}:generateContent).
var vertexAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return strings.Contains(r.URL.Path, "/models/") && strings.HasSuffix(r.URL.Path, ":generateContent") && r.Method == "POST"
	},
	parse: func(body []byte, r *http.Request) (map[string]any, error) {
		var in struct {
			Contents []struct {
				Role  string           `json:"role"`
				Parts []map[string]any `json:"parts"`
			} `json:"contents"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		// LastIndex is -1 when the path has no /models/: slicing with it used to
		// panic (slice bounds out of range), so reject the shape instead
		i := strings.LastIndex(r.URL.Path, "/models/")
		if i < 0 {
			return nil, errors.New("مسار vertex ناقصه /models/")
		}
		model := strings.TrimSuffix(r.URL.Path[i+len("/models/"):], ":generateContent")
		var msgs []map[string]string
		for _, c := range in.Contents {
			role := "user"
			if c.Role == "model" {
				role = "assistant"
			}
			msgs = append(msgs, map[string]string{"role": role, "content": textOf(c.Parts)})
		}
		return map[string]any{"model": model, "messages": msgs}, nil
	},
	encode: geminiAdapter.encode,
}

// cohereAdapter: Cohere chat (v1 /v1/chat with {message}, v2 /v2/chat with {messages}).
var cohereAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return (r.URL.Path == "/v1/chat" || r.URL.Path == "/v2/chat") && r.Method == "POST"
	},
	parse: func(body []byte, _ *http.Request) (map[string]any, error) {
		var in struct {
			Model    string           `json:"model"`
			Message  string           `json:"message"`
			Messages []map[string]any `json:"messages"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		msgs := in.Messages
		if len(msgs) == 0 && in.Message != "" {
			msgs = []map[string]any{{"role": "user", "content": in.Message}}
		}
		return map[string]any{"model": in.Model, "messages": msgs}, nil
	},
	encode: func(w http.ResponseWriter, status int, body []byte, stream bool) {
		var o struct {
			Choices []struct {
				Message struct {
					Role, Content string
				} `json:"message"`
			} `json:"choices"`
		}
		if status != 200 || json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		text := o.Choices[0].Message.Content
		out, _ := json.Marshal(map[string]any{
			"text":          text,
			"message":       map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": text}}},
			"finish_reason": "COMPLETE",
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(out)
	},
}

// tgiAdapter: HuggingFace Text Generation Inference /generate.
var tgiAdapter = wireAdapter{
	match: func(r *http.Request) bool {
		return (r.URL.Path == "/generate" || strings.HasSuffix(r.URL.Path, "/generate")) && r.Method == "POST"
	},
	parse: func(body []byte, _ *http.Request) (map[string]any, error) {
		var in struct {
			Inputs     string `json:"inputs"`
			Parameters *struct {
				MaxNewTokens float64 `json:"max_new_tokens"`
			} `json:"parameters"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		out := map[string]any{"model": "tgi", "messages": []map[string]any{{"role": "user", "content": in.Inputs}}}
		if in.Parameters != nil && in.Parameters.MaxNewTokens > 0 {
			out["max_tokens"] = in.Parameters.MaxNewTokens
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
		out, _ := json.Marshal(map[string]any{"generated_text": o.Choices[0].Message.Content})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(out)
	},
}

// llamacppAdapter: llama.cpp server /completion.
var llamacppAdapter = wireAdapter{
	match: func(r *http.Request) bool { return r.URL.Path == "/completion" && r.Method == "POST" },
	parse: func(body []byte, _ *http.Request) (map[string]any, error) {
		var in struct {
			Prompt   string  `json:"prompt"`
			NPredict float64 `json:"n_predict"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, err
		}
		// llama.cpp's native /completion carries no model name; route it as auto
		// so the gateway picks the best free model, like every other client.
		out := map[string]any{"model": "", "messages": []map[string]any{{"role": "user", "content": in.Prompt}}}
		if in.NPredict > 0 {
			out["max_tokens"] = in.NPredict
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
		out, _ := json.Marshal(map[string]any{"content": o.Choices[0].Message.Content, "stop": true})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write(out)
	},
}

// passthroughEncode returns the OpenAI-shaped body as-is (Azure is already OpenAI).
func passthroughEncode(w http.ResponseWriter, status int, body []byte, stream bool) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}

func init() {
	inboundAdapters = append(inboundAdapters, azureAdapter, cohereAdapter, tgiAdapter, llamacppAdapter)
	// vertexAdapter is matched via the gemini path branch in registerProtocols; register explicitly:
	inboundAdapters = append([]wireAdapter{vertexAdapter}, inboundAdapters...)
}
