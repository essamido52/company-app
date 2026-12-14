package app

// A24 part 1: what happened to each model, recorded with the time it happened.
//
// A model is never called "dead" from a guess. It is missing when the provider's own model
// list stopped listing it, and it is paid when a real answer said it costs money. Both
// carry the time they were seen, and nothing is deleted: a model that comes back keeps its
// history. A list that could not be read changes nothing, because an unreachable provider
// is not evidence about a model.

import (
	"net/http"
	"path/filepath"
	"sort"
	"time"
)

type mhModel struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	State     string `json:"state"` // present | missing | paid
	FirstSeen string `json:"first_seen"`
	LastSeen  string `json:"last_seen,omitempty"`
	ChangedAt string `json:"changed_at,omitempty"`
	LastFail  string `json:"last_fail,omitempty"`
	Fails     int    `json:"fails,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type mhDiff struct {
	Added   []string `json:"added"`
	Missing []string `json:"missing"`
	Back    []string `json:"back"`
	Paid    []string `json:"paid"`
}

type mhState struct {
	Items    map[string]*mhModel `json:"items"`
	LastScan string              `json:"last_scan"`
	Reason   string              `json:"reason"`
	Last     mhDiff              `json:"last_diff"`
	Unread   []string            `json:"unread_providers,omitempty"` // lists that could not be read
}

func mhKey(provider, model string) string { return provider + "|" + model }

func (g *Gateway) mhPath() string { return filepath.Join(g.P.Data(), "modelhealth.json") }

// mhLists reads each enabled provider's own model list. A provider that fails is reported
// as unread and changes nothing.
func (g *Gateway) mhLists() (map[string][]string, []string) {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	accs := append([]Account(nil), g.Accounts...)
	g.mu.Unlock()
	out := map[string][]string{}
	var unread []string
	for _, p := range provs {
		if !p.Enabled {
			continue
		}
		var a *Account
		for i := range accs {
			if accs[i].Provider == p.ID && accs[i].Enabled {
				a = &accs[i]
				break
			}
		}
		if a == nil {
			continue // no account: nothing to ask with
		}
		ids, err := g.fetchModels(p, *a)
		if err != nil {
			unread = append(unread, p.ID)
			continue
		}
		out[p.ID] = ids
	}
	sort.Strings(unread)
	return out, unread
}

// mhReconcile folds one read of the official lists into the record.
func (g *Gateway) mhReconcile(lists map[string][]string, unread []string, now time.Time, reason string) mhDiff {
	stamp := now.Format("2006-01-02 15:04:05")
	g.mhMu.Lock()
	defer g.mhMu.Unlock()
	if g.mh.Items == nil {
		g.mh.Items = map[string]*mhModel{}
	}
	var d mhDiff
	g.mu.Lock()
	paid := map[string]bool{}
	for k := range g.paidBlocked {
		paid[k] = true
	}
	g.mu.Unlock()
	for prov, ids := range lists {
		seen := map[string]bool{}
		for _, id := range ids {
			k := mhKey(prov, id)
			seen[id] = true
			it, ok := g.mh.Items[k]
			if !ok {
				it = &mhModel{Provider: prov, Model: id, State: "present", FirstSeen: stamp, LastSeen: stamp}
				g.mh.Items[k] = it
				d.Added = append(d.Added, k)
				continue
			}
			switch {
			case paid[prov+"/"+id]:
				if it.State != "paid" {
					it.State, it.ChangedAt, it.Detail = "paid", stamp, "بقى مدفوع"
					d.Paid = append(d.Paid, k)
				}
			case it.State == "missing" || it.State == "paid":
				it.State, it.ChangedAt, it.Detail = "present", stamp, ""
				d.Back = append(d.Back, k)
			}
			it.LastSeen = stamp
		}
		// only a list that was actually read can say a model is gone
		for k, it := range g.mh.Items {
			if it.Provider != prov || it.State == "missing" || seen[it.Model] {
				continue
			}
			if paid[prov+"/"+it.Model] {
				it.State, it.ChangedAt, it.Detail = "paid", stamp, "بقى مدفوع"
				d.Paid = append(d.Paid, k)
			} else {
				it.State, it.ChangedAt, it.Detail = "missing", stamp, "المزود مابقاش بيعلن عنه"
				d.Missing = append(d.Missing, k)
			}
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Missing)
	sort.Strings(d.Back)
	sort.Strings(d.Paid)
	g.mh.LastScan, g.mh.Reason, g.mh.Last, g.mh.Unread = stamp, reason, d, unread
	cp := g.mhSnapshotLocked()
	writeJSON(g.mhPath(), cp)
	return d
}

func (g *Gateway) mhSnapshotLocked() mhState {
	cp := mhState{Items: map[string]*mhModel{}, LastScan: g.mh.LastScan, Reason: g.mh.Reason, Last: g.mh.Last, Unread: g.mh.Unread}
	for k, v := range g.mh.Items {
		c := *v
		cp.Items[k] = &c
	}
	return cp
}

// mhRefresh reads every provider's list and records what changed.
func (g *Gateway) mhRefresh(reason string) mhDiff {
	lists, unread := g.mhLists()
	return g.mhReconcile(lists, unread, time.Now(), reason)
}

// mhLoad reads the stored record. With none stored the record starts empty; the first read
// of the lists fills it.
func (g *Gateway) mhLoad() {
	var st mhState
	if readJSON(g.mhPath(), &st) == nil && st.LastScan != "" {
		if st.Items == nil {
			st.Items = map[string]*mhModel{}
		}
		g.mhMu.Lock()
		g.mh = st
		g.mhMu.Unlock()
		return
	}
	g.mhMu.Lock()
	g.mh = mhState{Items: map[string]*mhModel{}}
	g.mhMu.Unlock()
}

// mhNoteFail records a real failure for one model, with its time. A failure is not proof
// that the model is gone: it stays a failure until the list or a real answer says more.
func (g *Gateway) mhNoteFail(provider, model, reason string) {
	if provider == "" || model == "" {
		return
	}
	stamp := time.Now().Format("2006-01-02 15:04:05")
	g.mhMu.Lock()
	defer g.mhMu.Unlock()
	if g.mh.Items == nil {
		g.mh.Items = map[string]*mhModel{}
	}
	k := mhKey(provider, model)
	it, ok := g.mh.Items[k]
	if !ok {
		it = &mhModel{Provider: provider, Model: model, State: "present", FirstSeen: stamp, LastSeen: stamp}
		g.mh.Items[k] = it
	}
	it.LastFail, it.Fails, it.Detail = stamp, it.Fails+1, reason
	cp := g.mhSnapshotLocked()
	writeJSON(g.mhPath(), cp)
}

// mhNoteOK: نجاح بيصفّر عدّاد الفشل، فالموديل بيرجع مكانه الطبيعي في السلسلة.
// z246: من غير ده، الموديل اللي فشل مرة يفضل متأخر للأبد.
func (g *Gateway) mhNoteOK(provider, model string) {
	if provider == "" || model == "" {
		return
	}
	g.mhMu.Lock()
	defer g.mhMu.Unlock()
	it, ok := g.mh.Items[mhKey(provider, model)]
	if !ok || it.Fails == 0 {
		return
	}
	it.Fails = 0
	cp := g.mhSnapshotLocked()
	writeJSON(g.mhPath(), cp)
}

// mhDemoted: موديل فشل مرتين ورا بعض (429/500) بيتحط في آخر السلسلة لفترة،
// مش بيتشال منها: السلسلة ماتخلصش بسببه، ولو كل حاجة تانية فشلت بيتجرب برضه.
func (g *Gateway) mhDemoted(provider, model string) bool {
	g.mhMu.Lock()
	defer g.mhMu.Unlock()
	it, ok := g.mh.Items[mhKey(provider, model)]
	return ok && it.Fails >= 2
}

// mhItems returns the record, sorted, for the screen.
func (g *Gateway) mhItems() []mhModel {
	g.mhMu.Lock()
	defer g.mhMu.Unlock()
	out := []mhModel{}
	for _, it := range g.mh.Items {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Model < out[j].Model
	})
	return out
}

func (g *Gateway) registerModelHealth(mux *http.ServeMux) {
	mux.HandleFunc("/api/modelhealth", func(w http.ResponseWriter, r *http.Request) {
		g.mhMu.Lock()
		meta := map[string]any{"last_scan": g.mh.LastScan, "reason": g.mh.Reason, "last_diff": g.mh.Last, "unread_providers": g.mh.Unread}
		g.mhMu.Unlock()
		meta["items"] = g.mhItems()
		meta["note"] = "ده السجل المخزّن بوقته، مش حالة حالية. «ناقص» معناها إن قايمة المزود الرسمية مابقاش فيها، و«مدفوع» معناها إن رد حقيقي قال كده. مفيش حاجة بتتمسح"
		jsonOut(w, meta)
	})
	mux.HandleFunc("/api/modelhealth/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		d := g.mhRefresh("refresh")
		g.mhMu.Lock()
		at := g.mh.LastScan
		unread := append([]string(nil), g.mh.Unread...)
		g.mhMu.Unlock()
		jsonOut(w, map[string]any{"ok": true, "last_scan": at, "diff": d, "unread_providers": unread})
	})
}

// mhLoop reads the lists once a day on its own. Read-only: no tokens are spent.
func (g *Gateway) mhLoop() {
	time.Sleep(3 * time.Minute)
	for {
		g.mhRefresh("daily")
		time.Sleep(24 * time.Hour)
	}
}
