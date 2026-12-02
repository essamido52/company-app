package app

// Diagnostics upload (handoff12, Mo-approved route): ONE-WAY, OPT-IN push of the
// redacted self-test report to a PRIVATE GitHub repo Mo owns, using a token Mo
// pastes himself (stored encrypted with the device key, never plaintext, never in
// reports). The publisher agent only READS the repo. The app refuses public repos.
// No remote control, no inbound channel, nothing runs unless Mo presses the button
// or turns on the auto-send toggle himself.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (g *Gateway) diagToken() string {
	g.mu.Lock()
	enc := g.settings.DiagTokenEnc
	g.mu.Unlock()
	if enc == "" {
		return ""
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return ""
	}
	b, err := decrypt(k, []byte(strings.TrimSpace(enc)))
	if err != nil {
		return ""
	}
	return string(b)
}

func (g *Gateway) handleDiagConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		g.mu.Lock()
		s := g.settings
		g.mu.Unlock()
		jsonOut(w, map[string]any{"repo": s.DiagRepo, "auto_send": s.DiagAutoSend, "has_token": s.DiagTokenEnc != ""})
		return
	}
	if r.Method != "POST" {
		writeErr(w, 405, "POST or GET")
		return
	}
	var in struct {
		Repo     string `json:"repo"`
		Token    string `json:"token"` // empty keeps the stored one
		AutoSend bool   `json:"auto_send"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	g.mu.Lock()
	g.settings.DiagRepo = strings.TrimSpace(in.Repo)
	g.settings.DiagAutoSend = in.AutoSend
	if in.Token != "" {
		k, err := loadMasterKey(g.P)
		if err != nil {
			g.mu.Unlock()
			writeErr(w, 500, "مفتاح التشفير مش متاح")
			return
		}
		enc, err := encrypt(k, []byte(in.Token))
		if err != nil {
			g.mu.Unlock()
			writeErr(w, 500, "التشفير فشل")
			return
		}
		g.settings.DiagTokenEnc = string(enc)
	}
	s := g.settings
	_ = writeJSON(g.P.Settings(), s)
	g.mu.Unlock()
	jsonOut(w, map[string]any{"ok": true, "repo": s.DiagRepo, "auto_send": s.DiagAutoSend, "has_token": s.DiagTokenEnc != ""})
}

// uploadDiagnostics pushes latest.json to diagnostics/ in a PRIVATE repo. Returns a
// user-readable result or an error; never leaks the token.
func (g *Gateway) uploadDiagnostics() (string, error) {
	repo := g.settings.DiagRepo
	tok := g.diagToken()
	if repo == "" || tok == "" {
		return "", fmt.Errorf("الرفع مش متظبط: ضيف repo خاص والتوكن في الإعدادات الأول")
	}
	repPath := filepath.Join(g.P.Data(), "diagnostics", "latest.json")
	content, err := os.ReadFile(repPath)
	if err != nil {
		return "", fmt.Errorf("مفيش تقرير — شغّل الفحص الذاتي الأول")
	}
	req, err := http.NewRequest("GET", "https://api.github.com/repos/"+repo, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := g.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("مش قادر أوصل GitHub: %s", redact(err.Error()))
	}
	var meta struct {
		Private bool `json:"private"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&meta)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("GitHub رد %d — اتأكد من الـ repo والتوكن", resp.StatusCode)
	}
	if !meta.Private {
		return "", fmt.Errorf("الـ repo ده public — التقارير بتترفع على repo خاص بس")
	}
	name := "diagnostics/selftest-" + time.Now().Format("20060102-150405") + ".json"
	body, _ := json.Marshal(map[string]string{
		"message": "diagnostics selftest " + time.Now().Format(time.RFC3339),
		"content": base64.StdEncoding.EncodeToString(content),
	})
	put, err := http.NewRequest("PUT", "https://api.github.com/repos/"+repo+"/contents/"+name, strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	put.Header.Set("Authorization", "Bearer "+tok)
	put.Header.Set("Accept", "application/vnd.github+json")
	presp, err := g.client.Do(put)
	if err != nil {
		return "", fmt.Errorf("الرفع فشل: %s", redact(err.Error()))
	}
	presp.Body.Close()
	if presp.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub رفض الرفع (%d)", presp.StatusCode)
	}
	return "اترفع على " + repo + "/" + name, nil
}

func (g *Gateway) handleDiagSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST")
		return
	}
	msg, err := g.uploadDiagnostics()
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	g.updateLog("diagnostics sent: " + msg)
	jsonOut(w, map[string]any{"ok": true, "result": msg})
}

func (g *Gateway) handleSelfCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		b, err := os.ReadFile(filepath.Join(g.P.Data(), "diagnostics", "latest.json"))
		if err != nil {
			writeErr(w, 404, "مفيش تقرير لسه — شغّل الفحص الأول")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(b)
		return
	}
	if r.Method != "POST" {
		writeErr(w, 405, "POST or GET")
		return
	}
	rep := g.RunSelfCheck()
	if g.settings.DiagAutoSend && g.settings.DiagTokenEnc != "" && g.settings.DiagRepo != "" { // opt-in only
		go func() {
			if msg, err := g.uploadDiagnostics(); err != nil {
				g.updateLog("diagnostics auto-send failed: " + err.Error())
			} else {
				g.updateLog("diagnostics auto-sent: " + msg)
			}
		}()
	}
	jsonOut(w, rep)
}
