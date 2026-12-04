package app

// A18 (group 2 #28, group 5 #7 in the build order): an outbound webhook when a
// run finishes. The owner sets the URL explicitly; the program POSTs the
// project name, the event and the time, once per finish. No payload of code
// or keys ever leaves: it is a ping, not a dump. Opt-in: no URL, no calls.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func (g *Gateway) webhookCfgFile() string { return scDataFile(g, "webhook-done.json") }

type webhookDoneCfg struct {
	URL string `json:"url"`
}

func (g *Gateway) registerWebhookDone(mux *http.ServeMux) {
	g.regAPI(mux, "/api/webhook/done", func(w http.ResponseWriter, r *http.Request) {
		var cfg webhookDoneCfg
		_ = readJSON(g.webhookCfgFile(), &cfg)
		if r.Method == "GET" {
			jsonOut(w, map[string]any{"ok": true, "url": cfg.URL})
			return
		}
		var in struct {
			URL string `json:"url"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		u := strings.TrimSpace(in.URL)
		if u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			writeErr(w, 400, "الرابط لازم يبدأ بـ http:// أو https://")
			return
		}
		cfg.URL = u
		if err := writeJSON(g.webhookCfgFile(), cfg); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "url": cfg.URL,
			"note": "بيبعت POST بالمشروع والحدث والوقت لما الشغل يخلص. مفيش كود ولا مفاتيح بتتبعت."})
	})
}

// fireDoneWebhook posts the finish event to the configured URL, once per run.
func (g *Gateway) fireDoneWebhook(project string) {
	var cfg webhookDoneCfg
	_ = readJSON(g.webhookCfgFile(), &cfg)
	if cfg.URL == "" {
		return
	}
	body, _ := json.Marshal(map[string]any{"event": "done", "project": project, "ts": time.Now().Format(time.RFC3339)})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", cfg.URL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.Mem.DB.Exec(`INSERT INTO events(project,ts,kind,role,model,item,text) VALUES(?,?,?,?,?,?,?)`,
			project, now(), "webhook", "system", "", 0, "فشل إرسال الـ webhook: "+err.Error())
		return
	}
	resp.Body.Close()
}
