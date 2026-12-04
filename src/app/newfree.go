package app

// A24 part 2: new free models, read from a provider's own public model list.
//
// Only a list the provider publishes without a key is read, and only when the owner presses
// the button: nothing goes out on its own. The pass does not search the web and does not add
// anything. A model is a candidate when the official list says it is free and the program does
// not already know it. Every candidate carries the source address and the time it was seen,
// and one that stops being listed is marked gone and kept.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const nfOfficialURL = "https://openrouter.ai/api/v1/models" // public list: documented at openrouter.ai/docs/api-reference/list-available-models

type nfCandidate struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	State     string `json:"state"` // new | gone
	Source    string `json:"source"`
	FirstSeen string `json:"first_seen"`
	LastSeen  string `json:"last_seen"`
}

type nfState struct {
	Items   map[string]*nfCandidate `json:"items"`
	Last    string                  `json:"last_scan"`
	Source  string                  `json:"source"`
	LastErr string                  `json:"last_error,omitempty"`
}

var nfMu sync.Mutex

func (g *Gateway) nfPath() string { return filepath.Join(g.P.Data(), "newfree.json") }

func (g *Gateway) nfLoad() nfState {
	var st nfState
	readJSON(g.nfPath(), &st)
	if st.Items == nil {
		st.Items = map[string]*nfCandidate{}
	}
	return st
}

// nfRead fetches the public list and returns the ids that the list itself marks free.
func (g *Gateway) nfRead(url string) ([]string, error) {
	req, _ := http.NewRequest("GET", url, nil) // no Authorization header: no key leaves the program
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return nil, errors.New("HTTP " + resp.Status)
	}
	var mr modelsResp
	if json.Unmarshal(b, &mr) != nil || len(mr.Data) == 0 {
		return nil, errors.New("رد غير مفهوم")
	}
	var ids []string
	for _, m := range mr.Data {
		if strings.HasSuffix(m.ID, ":free") || (m.Pricing != nil && isZero(m.Pricing.Prompt) && isZero(m.Pricing.Completion)) {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

func (g *Gateway) nfKnown(provider string) map[string]bool {
	known := map[string]bool{}
	g.mu.Lock()
	for _, id := range g.Models[provider] {
		known[id] = true
	}
	g.mu.Unlock()
	g.mhMu.Lock()
	for _, it := range g.mh.Items {
		if it.Provider == provider {
			known[it.Model] = true
		}
	}
	g.mhMu.Unlock()
	return known
}

// nfRefresh reads the list and folds it into the record. A list that could not be read
// changes nothing except the error and its time.
func (g *Gateway) nfRefresh(url string) nfState {
	nfMu.Lock()
	defer nfMu.Unlock()
	st := g.nfLoad()
	stamp := time.Now().Format("2006-01-02 15:04:05")
	st.Source = url
	ids, err := g.nfRead(url)
	if err != nil {
		st.LastErr = stamp + ": " + err.Error()
		writeJSON(g.nfPath(), st)
		return st
	}
	st.LastErr, st.Last = "", stamp
	known := g.nfKnown("openrouter")
	listed := map[string]bool{}
	for _, id := range ids {
		listed[id] = true
		k := "openrouter|" + id
		if it, ok := st.Items[k]; ok {
			it.LastSeen, it.State = stamp, "new"
			continue
		}
		if known[id] {
			continue // already known to the program: not a discovery
		}
		st.Items[k] = &nfCandidate{Provider: "openrouter", Model: id, State: "new", Source: url, FirstSeen: stamp, LastSeen: stamp}
	}
	for _, it := range st.Items {
		if !listed[it.Model] && it.State != "gone" {
			it.State = "gone"
		}
	}
	writeJSON(g.nfPath(), st)
	return st
}

func (g *Gateway) registerNewFree(mux *http.ServeMux) {
	mux.HandleFunc("/api/newfree", func(w http.ResponseWriter, r *http.Request) {
		nfMu.Lock()
		st := g.nfLoad()
		nfMu.Unlock()
		items := []nfCandidate{}
		for _, it := range st.Items {
			items = append(items, *it)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Model < items[j].Model })
		jsonOut(w, map[string]any{"items": items, "last_scan": st.Last, "source": st.Source, "last_error": st.LastErr,
			"note": "ده مقروء من قايمة المزود العامة بالزرار بس، بوقته. مفيش حاجة بتتضاف لوحدها: لو موديل عايزه، «حدّث قايمة الموديلات المجانية» بمفتاحك بتجيبه. مزودين تانيين محتاجين مفتاح، فمش بتتقري من هنا"})
	})
	mux.HandleFunc("/api/newfree/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		url := nfOfficialURL
		if g.updateSrcOverride && g.nfURL != "" { // tests run their own list server
			url = g.nfURL
		}
		st := g.nfRefresh(url)
		jsonOut(w, map[string]any{"ok": st.LastErr == "", "last_scan": st.Last, "last_error": st.LastErr, "count": len(st.Items)})
	})
}
