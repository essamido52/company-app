package app

// A real check with the owner's own key, on an explicit press only: one small request to
// one provider, and the exact request and the exact response are recorded so the owner can
// see what was sent and what came back. Nothing here runs by itself, and no key is ever
// written into the record or into a log: the authorization line is masked.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type liveRun struct {
	At           string `json:"at"`
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name,omitempty"`
	Account      string `json:"account,omitempty"`
	Model        string `json:"model"`
	Method       string `json:"method"`
	URL          string `json:"url"`
	Auth         string `json:"authorization"`
	Request      string `json:"request"`
	Status       int    `json:"status"`
	Response     string `json:"response"`
	Content      string `json:"content,omitempty"`       // the text the model actually answered
	FinishReason string `json:"finish_reason,omitempty"` // length means it ran out of room
	Ms           int64  `json:"ms"`
	Error        string `json:"error,omitempty"`
}

func (g *Gateway) livecheckPath() string { return filepath.Join(g.P.Data(), "livecheck.json") }

func (g *Gateway) livecheckHistory() []liveRun {
	var f struct {
		Runs []liveRun `json:"runs"`
	}
	readJSON(g.livecheckPath(), &f)
	return f.Runs
}

// liveCheckOnce sends one small real request and records both sides of it.
func (g *Gateway) liveCheckOnce(providerID, model string) (liveRun, error) {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	accs := append([]Account(nil), g.Accounts...)
	models := map[string][]string{}
	for k, v := range g.Models {
		models[k] = append([]string(nil), v...)
	}
	g.mu.Unlock()

	var p *Provider
	for i := range provs {
		if providerID != "" && provs[i].ID == providerID {
			p = &provs[i]
			break
		}
		if providerID == "" && provs[i].Enabled {
			for _, a := range accs {
				if a.Provider == provs[i].ID && a.Enabled {
					p = &provs[i]
					break
				}
			}
			if p != nil {
				break
			}
		}
	}
	if p == nil {
		if providerID != "" {
			return liveRun{}, errStr("المزود ده مش موجود: " + providerID)
		}
		return liveRun{}, errStr("مفيش مزود عليه حساب مفعّل. ضيف مفتاحك من صفحة «الموديلات والحسابات» الأول")
	}
	var acc *Account
	for i := range accs {
		if accs[i].Provider == p.ID && accs[i].Enabled {
			acc = &accs[i]
			break
		}
	}
	if acc == nil && isPollinationsProvider(*p) {
		a := pollAnon()
		acc = &a
	}
	if acc == nil {
		return liveRun{}, errStr("مفيش حساب مفعّل للمزود " + p.Name + ". ضيف مفتاحك من صفحة «الموديلات والحسابات»")
	}
	if model == "" {
		if l := models[p.ID]; len(l) > 0 {
			model = l[0]
		} else if len(p.StaticModels) > 0 {
			model = p.StaticModels[0]
		}
	}
	if model == "" {
		return liveRun{}, errStr("مفيش موديل معروف للمزود " + p.Name + ". اضغط «حدّث قايمة الموديلات» الأول، أو ابعت اسم الموديل مع الطلب")
	}

	// The cap has to leave room for a free reasoning model to think and still answer:
	// with a tiny cap the reasoning eats it, content comes back null and finish_reason is
	// "length". A check that only proves the network works is not a check.
	body := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": "رد بكلمة واحدة بس، من غير أي شرح."},
			{"role": "user", "content": "اكتب كلمة: تم"},
		},
		"max_tokens":  1024,
		"temperature": 0,
	}
	nb, _ := json.Marshal(body)
	url := baseURL(*p, *acc) + "/chat/completions"
	authNote := "Bearer *** (المفتاح مش بيتسجل)"
	if isPollinationsProvider(*p) {
		url, authNote = baseURL(*p, *acc)+"/openai", "من غير مفتاح (مجهول)"
	}
	run := liveRun{
		At:           time.Now().Format("2006-01-02 15:04:05"),
		Provider:     p.ID,
		ProviderName: p.Name,
		Account:      acc.Label,
		Model:        model,
		Method:       "POST",
		URL:          url,
		Auth:         authNote,
		Request:      string(nb),
	}
	start := time.Now()
	var resp *http.Response
	var err error
	if isPollinationsProvider(*p) {
		resp, _, err = g.pollPost(context.Background(), *p, body)
	} else if isPuterProvider(*p) {
		resp, err = g.puterChat(context.Background(), acc.Key, body)
	} else {
		req, _ := http.NewRequest("POST", url, bytes.NewReader(nb))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+acc.Key)
		resp, err = g.client.Do(req)
	}
	run.Ms = time.Since(start).Milliseconds()
	if err != nil {
		run.Error = redact(err.Error())
		g.livecheckSave(run)
		return run, errStr(run.Error)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	run.Status = resp.StatusCode
	run.Response = trunc(string(b), 4000)
	if resp.StatusCode != 200 {
		run.Error = "المزود رد بـ " + resp.Status
	} else {
		// success means real text came back, not just a 200
		var parsed struct {
			Choices []struct {
				Message struct {
					Content   string `json:"content"`
					Reasoning string `json:"reasoning"`
				} `json:"message"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if jerr := json.Unmarshal(b, &parsed); jerr != nil {
			run.Error = "الرد مش JSON مفهوم: " + redact(jerr.Error())
		} else if len(parsed.Choices) == 0 {
			run.Error = "الرد مفيهوش أي اختيار (choices فاضية)"
		} else {
			ch := parsed.Choices[0]
			run.Content = strings.TrimSpace(ch.Message.Content)
			run.FinishReason = ch.FinishReason
			if run.Content == "" {
				why := "الموديل رجع رد فاضي"
				if ch.FinishReason == "length" {
					why = "الموديل صرف السقف كله في التفكير ورجع نص فاضي (finish_reason=length)"
				} else if ch.FinishReason != "" {
					why += " (finish_reason=" + ch.FinishReason + ")"
				}
				run.Error = why
			}
		}
	}
	g.livecheckSave(run)
	if run.Error != "" {
		return run, errStr(run.Error)
	}
	return run, nil
}

func (g *Gateway) livecheckSave(run liveRun) {
	// the same record every other model call leaves, so the check shows up in
	// /api/requests like any other call, with the same fields
	g.recordCallFull(reqRec{
		At: run.At, Path: "/api/livecheck", Requested: run.Model, Model: run.Model,
		Provider: run.Provider, Status: run.Status, Ms: run.Ms,
		Request: run.Request, Response: run.Response, Err: run.Error,
	})
	hist := append([]liveRun{run}, g.livecheckHistory()...)
	if len(hist) > 5 {
		hist = hist[:5]
	}
	writeJSON(g.livecheckPath(), map[string]any{"runs": hist})
}

func (g *Gateway) registerLivecheck(mux *http.ServeMux) {
	mux.HandleFunc("/api/livecheck", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			jsonOut(w, map[string]any{
				"runs": g.livecheckHistory(),
				"note": "ده سجل آخر الفحوصات الحقيقية بوقتها، مش حالة حالية. الفحص بيتبعت بس لما تضغط الزرار، وبيصرف طلب واحد صغير من حسابك",
			})
			return
		case http.MethodPost:
		default:
			writeErr(w, 405, "GET أو POST بس")
			return
		}
		var in struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		}
		if r.Body != nil {
			json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in)
		}
		run, err := g.liveCheckOnce(in.Provider, in.Model)
		if err != nil && run.At == "" {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]any{"run": run, "ok": err == nil})
	})
}

// errStr is a tiny error type so the handler can return a plain Arabic sentence.
type errStr string

func (e errStr) Error() string { return string(e) }
