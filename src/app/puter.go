package app

// Puter compatibility bridge (automatic, built in): Puter's OpenAI-compatible
// endpoint (/puterai/openai/v1) requires a paid plan (free accounts get 402
// subscription_required), while the same models are free for every account through
// the driver's route (/drivers/call, interface puter-chat-completion) with the
// user's own auth token. This file translates OpenAI-shaped calls to that free
// route, so a free Puter account works with zero setup beyond pasting the token.
// It uses only Puter's documented public API with the user's own credential: no
// proxying, no session tricks, no limit bypassing.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// isPuterProvider reports whether this provider talks to Puter's API.
func isPuterProvider(p Provider) bool {
	return p.ID == "puter" || strings.Contains(p.BaseURL, "api.puter.com")
}

type puterDriverReq struct {
	Interface string         `json:"interface"`
	Method    string         `json:"method"`
	Args      map[string]any `json:"args"`
}

type puterDriverResp struct {
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// puterChat sends one OpenAI chat-completions request through Puter's free driver
// route and returns a synthetic *http.Response with an OpenAI-shaped JSON body,
// so the router/probe treat Puter exactly like any other provider. Puter answers
// driver errors with HTTP 200 + success:false, so error codes are mapped back to
// HTTP statuses the failover logic understands.
func (g *Gateway) puterChat(ctx context.Context, key string, req map[string]any) (*http.Response, error) {
	msgs, _ := req["messages"].([]any)
	args := map[string]any{
		"model":    req["model"],
		"messages": msgs,
		"stream":   false,
	}
	if mt, ok := req["max_tokens"].(float64); ok && mt > 0 {
		args["max_tokens"] = int(mt)
	}
	b, _ := json.Marshal(puterDriverReq{Interface: "puter-chat-completion", Method: "complete", Args: args})
	rq, _ := http.NewRequestWithContext(ctx, "POST", "https://api.puter.com/drivers/call", bytes.NewReader(b))
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Authorization", "Bearer "+key)
	resp, err := g.client.Do(rq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return synthResp(401, []byte(`{"error":{"message":"المفتاح مرفوض"}}`)), nil
	}
	if resp.StatusCode != 200 {
		return synthResp(resp.StatusCode, rb), nil
	}
	var dr puterDriverResp
	if json.Unmarshal(rb, &dr) != nil {
		return synthResp(502, []byte(`{"error":{"message":"رد غير مفهوم من Puter"}}`)), nil
	}
	if !dr.Success || dr.Error != nil {
		code, msg := "", "Puter رفض الطلب"
		if dr.Error != nil {
			code, msg = dr.Error.Code, dr.Error.Message
		}
		status := 502
		switch {
		case strings.Contains(code, "rate_limit") || strings.Contains(code, "usage_limit") || strings.Contains(code, "429"):
			status = 429
		case strings.Contains(code, "subscription") || strings.Contains(code, "payment"):
			status = 402
		case strings.Contains(code, "auth") || strings.Contains(code, "token") || strings.Contains(code, "permission"):
			status = 401
		}
		eb, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "code": code}})
		return synthResp(status, eb), nil
	}
	text := puterText(dr.Result)
	if text == "" {
		return synthResp(200, []byte(`{"choices":[]}`)), nil
	}
	model, _ := req["model"].(string)
	out, _ := json.Marshal(map[string]any{
		"id":      "chatcmpl-puter",
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": text},
			"finish_reason": "stop",
		}},
	})
	return synthResp(200, out), nil
}

// puterText pulls the reply text out of a puter-chat-completion result, whose
// content can be a plain string or a list of {text} parts.
func puterText(raw json.RawMessage) string {
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &msg) != nil || len(msg.Message.Content) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(msg.Message.Content, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(msg.Message.Content, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

// puterModels lists Puter's chat models from the public catalogue endpoint.
func (g *Gateway) puterModels(key string) ([]string, error) {
	req, _ := http.NewRequest("GET", "https://api.puter.com/puterai/chat/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return nil, errors.New("HTTP " + resp.Status)
	}
	var ids []string
	var arr []string
	if json.Unmarshal(b, &arr) == nil {
		ids = arr
	} else {
		var obj struct {
			Models []string `json:"models"`
			Data   []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(b, &obj) == nil {
			ids = append(ids, obj.Models...)
			for _, m := range obj.Data {
				ids = append(ids, m.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("قائمة موديلات فاضية")
	}
	return ids, nil
}

// synthResp builds a local *http.Response for a translated upstream answer.
func synthResp(status int, body []byte) *http.Response {
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode:    status,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}
