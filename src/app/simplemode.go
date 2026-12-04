package app

// A18 (group 1 #12, order item 5): simple-language mode. When it is on, the
// company explains in plain everyday Egyptian Arabic: short sentences, no jargon
// without a one-line meaning, one next step. It only shapes how the chat
// answers. Specs, plans, code and checks are untouched. Off by default.

import "net/http"

const simpleModeSystem = "وضع الشرح المبسّط شغال: اشرح بعامية مصرية بسيطة كأنك بتكلم حد مش تقني. جمل قصيرة. أي مصطلح تقني اشرحه في سطر واحد أول ما يظهر. ادّي خطوة تالية واحدة واضحة في آخر الرد. متقلّلش من دقة المعلومة، بس بسّط الكلام."

func (g *Gateway) scSimpleFile() string { return scDataFile(g, "simple-mode.json") }

func (g *Gateway) simpleModeOn() bool {
	var c struct {
		On bool `json:"on"`
	}
	_ = readJSON(g.scSimpleFile(), &c)
	return c.On
}

func (g *Gateway) registerSimpleMode(mux *http.ServeMux) {
	g.regAPI(mux, "/api/simple-mode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			var in struct {
				On bool `json:"on"`
			}
			if !readJSONBody(w, r, &in) {
				return
			}
			if err := writeJSON(g.scSimpleFile(), map[string]bool{"on": in.On}); err != nil {
				writeErr(w, 500, "مقدرتش أحفظ")
				return
			}
		}
		jsonOut(w, map[string]any{"ok": true, "on": g.simpleModeOn(),
			"note": "بيأثر على ردود الشات بس. المواصفات والخطة والكود زي ما هما."})
	})
}
