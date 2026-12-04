package app

// A18 (group 1 #30, group 5 #4 in the build order): instant Arabic/English
// translation in the chat. Explicit button only: every translation is one real
// model call through the gateway, and the answer says so. Nothing is sent on
// its own.

import (
	"net/http"
	"strings"
)

func (g *Gateway) registerTranslate(mux *http.ServeMux) {
	g.regAPI(mux, "/api/translate", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			writeErr(w, 400, "اكتب نص الأول")
			return
		}
		if len(text) > 4000 {
			writeErr(w, 400, "النص طويل (الحد 4000 حرف). قسّمه.")
			return
		}
		// direction from the text itself: mostly Arabic letters -> English, else Arabic
		arabic, other := 0, 0
		for _, c := range text {
			switch {
			case c >= 0x0600 && c <= 0x06FF:
				arabic++
			case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
				other++
			}
		}
		to := "الإنجليزي"
		if arabic <= other {
			to = "العربي"
		}
		out, _, err := g.chatLLM(r.Context(), "auto", "", []Msg{{Role: "user", Content: "ترجم النص ده لـ" + to + " بس، من غير أي شرح أو إضافات:\n\n" + text}})
		if err != nil {
			writeErr(w, 502, "الترجمة ماقدرتش تتم دلوقتي: "+err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "to": to, "translation": strings.TrimSpace(out),
			"note": "ترجمة بالموديل النشط (طلب واحد لكل زرار)."})
	})
}
