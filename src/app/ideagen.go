package app

// A18 (group 1 #22, order item 4): a free project idea generator. Explicit
// button only: one real model call per click, never automatic. The ideas come
// back as a list the owner can save to the idea box one by one. Nothing is
// saved or started for him.

import (
	"context"
	"net/http"
	"strings"
)

// ideaGenLLM is the model call; tests replace it so no real request is spent.
var ideaGenLLM = func(ctx context.Context, g *Gateway, prompt string) (string, error) {
	out, _, err := g.chatLLM(ctx, "auto", "", []Msg{{Role: "user", Content: prompt}})
	return out, err
}

// parseIdeaLines turns the model's answer into up to 6 clean one-line ideas.
func parseIdeaLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		ln = strings.TrimLeft(ln, "-*•0123456789.) ")
		ln = strings.ReplaceAll(ln, "**", "")
		ln = strings.TrimSpace(ln)
		if len([]rune(ln)) < 6 {
			continue
		}
		if r := []rune(ln); len(r) > 200 {
			ln = string(r[:200])
		}
		out = append(out, ln)
		if len(out) == 6 {
			break
		}
	}
	return out
}

func (g *Gateway) registerIdeaGen(mux *http.ServeMux) {
	g.regAPI(mux, "/api/ideas/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Topic string `json:"topic"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		topic := strings.TrimSpace(in.Topic)
		if len(topic) > 200 {
			topic = topic[:200]
		}
		prompt := "اقترح 5 أفكار مشاريع برمجية صغيرة تتبني بأدوات ومكتبات مجانية بالكامل (من غير أي خدمة مدفوعة)، كل فكرة في سطر واحد قصير بالعامية المصرية، من غير شرح زيادة."
		if topic != "" {
			prompt += " المجال: " + topic + "."
		}
		out, err := ideaGenLLM(r.Context(), g, prompt)
		if err != nil {
			writeErr(w, 502, "مقدرتش أولّد أفكار دلوقتي: "+err.Error())
			return
		}
		ideas := parseIdeaLines(out)
		if len(ideas) == 0 {
			writeErr(w, 502, "الموديل رجّع رد مش مفهوم. جرّب تاني.")
			return
		}
		jsonOut(w, map[string]any{"ok": true, "ideas": ideas, "note": "مكالمة موديل واحدة بضغطة زرار. مفيش حاجة اتحفظت. دوس «احفظ» على اللي يعجبك."})
	})
}
