package app

// Model probe: sends one tiny request to every model so dead ones (no license, no credit, gone, timeout) are skipped.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type probeFail struct {
	Model  string `json:"model"`
	Status int    `json:"status"`
	Reason string `json:"reason"`
}

type probeState struct {
	mu       sync.Mutex
	Running  bool        `json:"running"`
	Total    int         `json:"total"`
	Done     int         `json:"done"`
	OK       int         `json:"ok"`
	Limited  int         `json:"limited"`
	Failed   int         `json:"failed"`
	Failures []probeFail `json:"failures"`
	Working  []string    `json:"working"`
	Started  string      `json:"started"`
	Finished string      `json:"finished,omitempty"`
}

func (g *Gateway) probeOne(c candidate) (status int, reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, _ := json.Marshal(map[string]any{"model": c.Model, "max_tokens": 16, "messages": []map[string]string{{"role": "user", "content": "قول كلمة واحدة: تمام"}}})
	var resp *http.Response
	var err error
	if isPuterProvider(c.Prov) {
		var req map[string]any
		_ = json.Unmarshal(b, &req)
		resp, err = g.puterChat(ctx, c.Acc.Key, req)
	} else {
		var rq *http.Request
		rq, _ = http.NewRequestWithContext(ctx, "POST", baseURL(c.Prov, c.Acc)+"/chat/completions", bytes.NewReader(b))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("Authorization", "Bearer "+c.Acc.Key)
		resp, err = g.client.Do(rq)
	}
	if err != nil {
		if ctx.Err() != nil {
			return 0, "timeout"
		}
		return 0, "network"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == 200 {
		var o struct {
			Choices []struct {
				Message struct{ Content string } `json:"message"`
			} `json:"choices"`
		}
		if json.Unmarshal(body, &o) != nil || len(o.Choices) == 0 {
			return 200, "reply_not_valid"
		}
		return 200, ""
	}
	return resp.StatusCode, redact(truncate(strings.TrimSpace(string(body)), 120))
}

var resetRe = regexp.MustCompile(`reset after (\d+)\s*m(?:\s*(\d+)\s*s)?|reset after (\d+)\s*s`)

// resetDur parses "reset after 1m 9s" / "reset after 50s" hints the gateway relays from the provider.
func resetDur(s string) time.Duration {
	m := resetRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	var d time.Duration
	if m[1] != "" {
		n, _ := strconv.Atoi(m[1])
		d = time.Duration(n) * time.Minute
	}
	sec := m[2]
	if sec == "" {
		sec = m[3]
	}
	if sec != "" {
		n, _ := strconv.Atoi(sec)
		d += time.Duration(n) * time.Second
	}
	if d < time.Minute {
		d = time.Minute
	}
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	return d
}

// ProbeAll tests every ranked model (tier -1 embeddings/guard are skipped).
// Models of one account are probed one by one (parallel probing of one account trips the
// provider's own rate limit and falsely marks healthy models dead); accounts run in parallel.
func (g *Gateway) ProbeAll(ps *probeState) {
	var list []candidate
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	g.mu.Unlock()
	for _, p := range provs {
		if !p.Enabled || isPollinationsProvider(p) { // a probe would spend one of its 100 daily replies
			continue
		}
		for _, a := range g.usableAccounts(p) {
			g.mu.Lock()
			ms := append([]string(nil), g.Models[p.ID]...)
			g.mu.Unlock()
			for _, m := range ms {
				if g.tierOf(m) == -1 {
					continue
				}
				list = append(list, candidate{Prov: p, Acc: a, Model: m})
			}
		}
	}
	ps.mu.Lock()
	ps.Running, ps.Total, ps.Done, ps.OK, ps.Limited, ps.Failed = true, len(list), 0, 0, 0, 0
	ps.Failures, ps.Working, ps.Started = nil, nil, time.Now().Format("15:04")
	ps.mu.Unlock()
	groups := map[string][]candidate{}
	var order []string
	for _, c := range list {
		if _, ok := groups[c.Acc.ID]; !ok {
			order = append(order, c.Acc.ID)
		}
		groups[c.Acc.ID] = append(groups[c.Acc.ID], c)
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, id := range order {
		wg.Add(1)
		sem <- struct{}{}
		go func(cs []candidate) {
			defer wg.Done()
			defer func() { <-sem }()
			for _, c := range cs {
				st, why := g.probeOne(c)
				if why == "timeout" { // one retry: cold models often need a second shot
					st, why = g.probeOne(c)
				}
				ps.mu.Lock()
				ps.Done++
				key := "model:" + c.Acc.ID + "|" + c.Model
				switch {
				case st == 200 && why == "":
					ps.OK++
					ps.Working = append(ps.Working, c.Model)
					g.mu.Lock()
					delete(g.cool, key) // alive again
					g.mu.Unlock()
				case st == 429 || resetDur(why) > 0:
					ps.Limited++ // alive but at its limit right now: cool it exactly until its reset
					ps.Working = append(ps.Working, c.Model)
					d := resetDur(why)
					if d == 0 {
						d = 10 * time.Minute
					}
					g.mu.Lock()
					g.cool[key] = g.now().Add(d)
					g.mu.Unlock()
				case st == 401:
					ps.Failed++
					ps.Failures = append(ps.Failures, probeFail{c.Model, st, "المفتاح مرفوض"})
				default:
					ps.Failed++
					if why == "" {
						why = "رد مش سليم"
					}
					ps.Failures = append(ps.Failures, probeFail{c.Model, st, why})
					d := 24 * time.Hour
					if why == "timeout" || why == "network" || st >= 500 {
						d = 6 * time.Hour
					}
					g.mu.Lock()
					g.cool[key] = g.now().Add(d)
					g.mu.Unlock()
				}
				ps.mu.Unlock()
			}
		}(groups[id])
	}
	wg.Wait()
	ps.mu.Lock()
	ps.Running = false
	ps.Finished = time.Now().Format("15:04")
	sort.Strings(ps.Working)
	ps.mu.Unlock()
	g.saveState()
}

func (g *Gateway) registerProbe(mux *http.ServeMux) {
	ps := g.probe
	// 192: البحث عن مزودين وموديلات مجانية جديدة. بيرجع العدد والنتيجة، ومش بيضيف
	// أي موديل قبل ما يرد على نداء حقيقي.
	mux.HandleFunc("/api/models/discover-free", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), discoveryTimeout)
		defer cancel()
		res := g.discoverFreeModels(ctx, "")
		g.async(g.saveState)
		jsonOut(w, res)
	})
	mux.HandleFunc("/api/models/probe", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			ps.mu.Lock()
			if ps.Running {
				// a probe is already going (the auto probe owns the slot at start): answer
				// with the live state so the button always shows the running check.
				ps.mu.Unlock()
			} else {
				ps.Running = true
				ps.mu.Unlock()
				g.async(func() { g.ProbeAll(ps) })
			}
		}
		ps.mu.Lock()
		defer ps.mu.Unlock()
		jsonOut(w, map[string]any{"running": ps.Running, "total": ps.Total, "done": ps.Done, "ok": ps.OK, "limited": ps.Limited, "failed": ps.Failed, "failures": ps.Failures, "working": ps.Working, "started": ps.Started, "finished": ps.Finished})
	})
}
