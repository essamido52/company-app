package app

// D3: context compaction. When a conversation passes a token limit, the older
// part is summarised by a model and replaced with one summary message.

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

func sdMsgsTokens(msgs []Msg) int {
	n := 0
	for _, m := range msgs {
		n += sdTokens(m.Content) + 4
	}
	return n
}

// sdCompact returns the (possibly shortened) conversation, whether it compacted, and the summary.
func sdCompact(ctx context.Context, llm LLM, model string, msgs []Msg, limit, keepLast int) ([]Msg, bool, string, error) {
	if limit < 200 {
		limit = 200
	}
	if keepLast < 2 {
		keepLast = 2
	}
	if sdMsgsTokens(msgs) <= limit || len(msgs) <= keepLast {
		return msgs, false, "", nil
	}
	old, recent := msgs[:len(msgs)-keepLast], msgs[len(msgs)-keepLast:]
	var b strings.Builder
	for _, m := range old {
		b.WriteString(m.Role + ": " + sdClip(m.Content, 3000) + "\n")
	}
	text, _, err := llm(ctx, model, "", []Msg{
		{"system", "لخّص المحادثة دي في نقط قصيرة: القرارات، الحقائق المهمة، والمطلوب لسه. حافظ على أسماء الملفات والأرقام."},
		{"user", b.String()},
	})
	if err != nil {
		return msgs, false, "", err
	}
	if strings.TrimSpace(text) == "" {
		return msgs, false, "", errors.New("الموديل رجّع ملخص فاضي، المحادثة اتساب زي ما هي")
	}
	out := append([]Msg{{"system", "ملخص المحادثة السابقة:\n" + text}}, recent...)
	return out, true, text, nil
}

func (g *Gateway) registerCompaction(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/compact", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Limit    int `json:"limit"`
			KeepLast int `json:"keep_last"`
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		var msgs []Msg
		for _, m := range in.Messages {
			msgs = append(msgs, Msg{m.Role, m.Content})
		}
		if in.Limit == 0 {
			in.Limit = 6000
		}
		if in.KeepLast == 0 {
			in.KeepLast = 6
		}
		before := sdMsgsTokens(msgs)
		out, did, sum, err := sdCompact(r.Context(), g.chatLLM, in.Model, msgs, in.Limit, in.KeepLast)
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		type o struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}
		var res []o
		for _, m := range out {
			res = append(res, o{m.Role, m.Content})
		}
		jsonOut(w, map[string]any{"ok": true, "compacted": did, "tokens_before": before, "tokens_after": sdMsgsTokens(out), "summary": sum, "messages": res})
	})
}
