package app

// 5: the protocol calibration runs inside the program, on the owner's machine, with the key that
// is already stored there. Nothing about the key leaves: it is never printed, never logged,
// never written into the result file, and every string that comes back from a provider is
// scrubbed of it before it is shown or saved.
//
// It is small on purpose: one short fixed prompt, the cheapest model the provider lists, at most
// twelve calls in total, and it only runs when the owner presses the button. A calibration that
// spends requests on its own is exactly what Mo said not to build.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type calibRow struct {
	Protocol  string `json:"protocol"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	OK        bool   `json:"ok"`
	MS        int64  `json:"ms"`
	Reply     string `json:"reply,omitempty"`
	ErrorKind string `json:"error_kind,omitempty"`
	ErrorText string `json:"error_text,omitempty"`
}

type calibResult struct {
	OK        bool       `json:"ok"`
	Rows      []calibRow `json:"rows"`
	Calls     int        `json:"calls"`
	Saved     string     `json:"saved"`
	Note      string     `json:"note"`
	Prompt    string     `json:"prompt"`
	MaxCalls  int        `json:"max_calls"`
	HasAnyKey bool       `json:"has_any_key"`
}

// calibPrompt is the whole test: one short sentence, one short answer.
const calibPrompt = "Reply with the single word: OK"

const calibMaxCalls = 12

// calibProtocol names the wire style of a provider from its address, because that is the only
// thing the program knows for sure about it.
func calibProtocol(p Provider) string {
	u := strings.ToLower(p.BaseURL + " " + p.ID + " " + p.Name)
	switch {
	case strings.Contains(u, "11434") || strings.Contains(u, "ollama"):
		return "Ollama"
	case strings.Contains(u, "anthropic"):
		return "Anthropic"
	}
	return "OpenAI-compatible"
}

// cheapPick picks the model most likely to cost the least, and says why it was picked.
func cheapPick(models []string) (string, string) {
	if len(models) == 0 {
		return "", ""
	}
	for _, m := range models {
		l := strings.ToLower(m)
		for _, w := range []string{"mini", "flash", "haiku", "small", "lite", "free", "8b", "3b"} {
			if strings.Contains(l, w) {
				return m, "اسم الموديل فيه " + w + " (الأرخص عادة)"
			}
		}
	}
	return models[len(models)-1], "آخر موديل في قائمة المزود"
}

// scrubKeys removes every stored key from a string before it is shown or written anywhere.
func (g *Gateway) scrubKeys(s string) string {
	for _, a := range g.Accounts {
		if len(a.Key) >= 8 && strings.Contains(s, a.Key) {
			s = strings.ReplaceAll(s, a.Key, "***")
		}
	}
	return s
}

// calibTargets is one row per provider the owner actually has, with the model to try.
func (g *Gateway) calibTargets() []calibRow {
	seen := map[string]bool{}
	var out []calibRow
	for _, a := range g.Accounts {
		if !a.Enabled || seen[a.Provider] {
			continue
		}
		seen[a.Provider] = true
		var p Provider
		for _, x := range g.Providers {
			if x.ID == a.Provider {
				p = x
				break
			}
		}
		models := g.Models[a.Provider]
		if len(models) == 0 {
			models = p.StaticModels
		}
		model, _ := cheapPick(models)
		proto := calibProtocol(p)
		row := calibRow{Protocol: proto, Provider: a.Provider, Model: model}
		if strings.TrimSpace(a.Key) == "" && proto != "Ollama" {
			row.ErrorKind = "مفيش مفتاح مخزّن"
			row.ErrorText = "الحساب موجود من غير مفتاح، فمفيش حاجة تتقاس"
		}
		out = append(out, row)
		if len(out) >= calibMaxCalls {
			break
		}
	}
	return out
}

// runProtocolCalibration makes the real calls, one per provider, and returns a row for each
// protocol even when the owner has no provider of that kind.
func (g *Gateway) runProtocolCalibration(ctx context.Context) calibResult {
	res := calibResult{OK: true, Prompt: calibPrompt, MaxCalls: calibMaxCalls}
	targets := g.calibTargets()
	for _, a := range g.Accounts {
		if a.Enabled && strings.TrimSpace(a.Key) != "" {
			res.HasAnyKey = true
		}
	}
	if len(targets) == 0 {
		res.Note = "مفيش أي حساب مزود مخزّن على الجهاز ده، فمفيش حاجة تتقاس. ضيف حساب ومفتاحه الأول."
		for _, p := range []string{"OpenAI-compatible", "Anthropic", "Ollama"} {
			res.Rows = append(res.Rows, calibRow{Protocol: p, ErrorKind: "مفيش مفتاح مخزّن"})
		}
		return res
	}
	for _, row := range targets {
		if row.ErrorKind != "" || row.Model == "" {
			if row.Model == "" && row.ErrorKind == "" {
				row.ErrorKind = "مفيش موديل في قائمة المزود"
			}
			res.Rows = append(res.Rows, row)
			continue
		}
		start := time.Now()
		txt, _, err := g.chatLLM(ctx, row.Model, "", []Msg{{Role: "user", Content: calibPrompt}})
		row.MS = time.Since(start).Milliseconds()
		res.Calls++
		if err != nil {
			row.OK = false
			row.ErrorText = trunc(g.scrubKeys(err.Error()), 200)
			row.ErrorKind = modelDefectRule(row.ErrorText)
			if row.ErrorKind == "" {
				row.ErrorKind = "خطأ من المزود"
			}
		} else {
			row.OK = strings.TrimSpace(txt) != ""
			row.Reply = trunc(g.scrubKeys(strings.TrimSpace(txt)), 60)
			if !row.OK {
				row.ErrorKind = modelDefectRule("")
			}
		}
		res.Rows = append(res.Rows, row)
	}
	// every protocol gets its line, so an absent one is said out loud instead of missing
	for _, p := range []string{"OpenAI-compatible", "Anthropic", "Ollama"} {
		found := false
		for _, r := range res.Rows {
			if r.Protocol == p {
				found = true
				break
			}
		}
		if !found {
			res.Rows = append(res.Rows, calibRow{Protocol: p, ErrorKind: "مفيش مزود من النوع ده مسجل"})
		}
	}
	if path, err := g.calibSave(res); err == nil {
		res.Saved = path
	}
	res.Note = fmt.Sprintf("%d طلب حقيقي، برومبت ثابت قصير، أرخص موديل عند كل مزود. النتيجة محفوظة في ملف النتايج، والمفتاح مش مكتوب في أي حاجة.", res.Calls)
	return res
}

// calibSave writes the result file. It is scrubbed first, and the file never holds a key.
func (g *Gateway) calibSave(res calibResult) (string, error) {
	dir := filepath.Join(g.P.Root, "calibration")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "protocols-"+time.Now().Format("20060102-150405")+".json")
	b, err := json.MarshalIndent(res, "", " ")
	if err != nil {
		return "", err
	}
	b = []byte(g.scrubKeys(string(b)))
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// calibLast reads the newest result file, so the page shows the real last numbers after a
// restart instead of an empty card.
func (g *Gateway) calibLast() (*calibResult, error) {
	dir := filepath.Join(g.P.Root, "calibration")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	newest := ""
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") && e.Name() > newest {
			newest = e.Name()
		}
	}
	if newest == "" {
		return nil, fmt.Errorf("مفيش معايرة محفوظة لسه")
	}
	b, err := os.ReadFile(filepath.Join(dir, newest))
	if err != nil {
		return nil, err
	}
	var res calibResult
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, err
	}
	res.Saved = filepath.Join(dir, newest)
	return &res, nil
}

func (g *Gateway) registerCalibration(mux *http.ServeMux) {
	g.regAPI(mux, "/api/protocols/calibrate", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
		defer cancel()
		res := g.runProtocolCalibration(ctx)
		jsonOut(w, res)
	})
	g.regAPI(mux, "/api/protocols/calibration", func(w http.ResponseWriter, r *http.Request) {
		res, err := g.calibLast()
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "note": err.Error()})
			return
		}
		jsonOut(w, res)
	})
}

// hostOf is used by the tests to prove the protocol naming follows the real address.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}
