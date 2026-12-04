package app

// A38: a stored inventory of what is on this machine, plus reconciliation.
//
// The first run takes a full inventory and records it. After that the stored inventory
// is what the screens show, each item with the last time it was seen and the time of
// the last scan. The program compares the inventory with the machine at start-up and on
// an explicit refresh (POST /api/inventory/refresh), and records what was added, what is
// gone and what changed. An item that is gone is marked "removed" and is never shown as
// present. Nothing is deleted: not from the inventory, and not the user's own data
// (accounts imported from a tool that is now gone stay where they are).
//
// "Installed" and "running" are different claims. The inventory only ever says what a
// file, a folder or a PATH lookup showed. Running is claimed only from a real connection
// attempt, with the time it was made (see inventoryProbeLocal).

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type invItem struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Label     string `json:"label"`
	State     string `json:"state"` // present | removed
	FirstSeen string `json:"first_seen"`
	LastSeen  string `json:"last_seen"`
	RemovedAt string `json:"removed_at,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type invDiff struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []string `json:"changed"`
}

type invState struct {
	Items    map[string]*invItem `json:"items"`
	LastScan string              `json:"last_scan"`
	Reason   string              `json:"reason"`
	Last     invDiff             `json:"last_diff"`
}

func invKey(kind, id string) string { return kind + "|" + id }

func (g *Gateway) inventoryPath() string { return filepath.Join(g.P.Data(), "inventory.json") }

// invKinds are the kinds of item the inventory records.
var invKinds = []string{"opencode-config", "9router-config", "editor-extension", "mcp-config", "local-tool"}

// scanDevice reads the machine now, for every kind. Only names and paths, never
// file contents.
func (g *Gateway) scanDevice() []invItem {
	var out []invItem
	for _, k := range invKinds {
		out = append(out, g.scanDeviceKind(k)...)
	}
	return out
}

// scanDeviceKind reads the machine now for one kind.
func (g *Gateway) scanDeviceKind(kind string) []invItem {
	var out []invItem
	switch kind {
	case "opencode-config":
		for _, p := range openCodeConfigs() {
			out = append(out, invItem{Kind: kind, ID: p, Label: "OpenCode: " + filepath.Base(p)})
		}
	case "9router-config":
		for _, d := range routerConfigDirs() {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				out = append(out, invItem{Kind: kind, ID: d, Label: "9Router: " + d})
			}
		}
	case "editor-extension":
		for _, name := range discoverExtensions() {
			out = append(out, invItem{Kind: kind, ID: name, Label: name})
		}
	case "local-tool":
		// a runtime or gateway that is installed on this machine: on PATH, or in one of
		// its known folders. Installed only; whether it answers is a separate probe.
		for _, lt := range knownLocalTools() {
			if lt.name == "OpenCode" {
				continue // opencode-config records OpenCode with its config files
			}
			exe := localToolExe(lt.name)
			if exe == "" {
				continue
			}
			if onPATH(exe) {
				out = append(out, invItem{Kind: kind, ID: lt.name, Label: lt.name, Detail: "PATH"})
				continue
			}
			for _, f := range lt.folders {
				if f != "" && folderHasExe(f, exe) {
					out = append(out, invItem{Kind: kind, ID: lt.name, Label: lt.name, Detail: f})
					break
				}
			}
		}
	case "mcp-config":
		for _, p := range append(append([]string{}, mcpConfigPaths()...), mcpConfigPathsDiscovered()...) {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				out = append(out, invItem{Kind: kind, ID: p, Label: "MCP: " + p})
			}
		}
	}
	return out
}

// reconcile folds one scan into the inventory and reports the differences.
// kinds limits the pass to the given kinds (nil = every kind): a scan of one kind must
// not mark another kind removed.
func (st *invState) reconcile(scan []invItem, now time.Time, reason string, kinds []string) invDiff {
	only := map[string]bool{}
	for _, k := range kinds {
		only[k] = true
	}
	if st.Items == nil {
		st.Items = map[string]*invItem{}
	}
	stamp := now.Format("2006-01-02 15:04:05")
	var d invDiff
	seen := map[string]bool{}
	for _, it := range scan {
		k := invKey(it.Kind, it.ID)
		if seen[k] {
			continue
		}
		seen[k] = true
		old, ok := st.Items[k]
		switch {
		case !ok:
			it.State, it.FirstSeen, it.LastSeen = "present", stamp, stamp
			c := it
			st.Items[k] = &c
			d.Added = append(d.Added, k)
		case old.State == "removed":
			old.State, old.LastSeen, old.RemovedAt = "present", stamp, ""
			old.Label = it.Label
			d.Changed = append(d.Changed, k+" (back)")
		default:
			old.LastSeen = stamp
			if old.Label != it.Label {
				old.Label = it.Label
				d.Changed = append(d.Changed, k)
			}
		}
	}
	for k, old := range st.Items {
		if len(only) > 0 && !only[old.Kind] {
			continue
		}
		if old.State == "present" && !seen[k] {
			old.State, old.RemovedAt = "removed", stamp
			d.Removed = append(d.Removed, k)
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Removed)
	sort.Strings(d.Changed)
	st.LastScan, st.Reason, st.Last = stamp, reason, d
	return d
}

// inventoryRefresh scans the machine, reconciles, and stores the result.
func (g *Gateway) inventoryRefresh(reason string) invDiff {
	scan := g.scanDevice()
	g.invMu.Lock()
	defer g.invMu.Unlock()
	d := g.inv.reconcile(scan, time.Now(), reason, nil)
	os.MkdirAll(g.P.Data(), 0o755)
	writeJSON(g.inventoryPath(), g.inv)
	return d
}

// inventorySyncKind compares one kind with the machine now and stores the result. The
// other kinds keep what the last full scan recorded. Used by a read that has always
// looked at the disk (the MCP config scan), so its answer stays true without a full
// device scan on a timer.
func (g *Gateway) inventorySyncKind(kind, reason string) invDiff {
	scan := g.scanDeviceKind(kind)
	g.invMu.Lock()
	defer g.invMu.Unlock()
	d := g.inv.reconcile(scan, time.Now(), reason, []string{kind})
	os.MkdirAll(g.P.Data(), 0o755)
	writeJSON(g.inventoryPath(), g.inv)
	return d
}

// inventoryLoad reads the stored inventory; with none stored this is the first run and
// a full scan is taken.
func (g *Gateway) inventoryLoad() {
	var st invState
	if readJSON(g.inventoryPath(), &st) == nil && st.LastScan != "" {
		g.invMu.Lock()
		g.inv = st
		g.invMu.Unlock()
		g.inventoryRefresh("start-up")
		return
	}
	g.inventoryRefresh("first run")
}

// inventoryItems returns the stored items of one kind (kind "" = all), sorted.
func (g *Gateway) inventoryItems(kind string) []invItem {
	g.invMu.Lock()
	defer g.invMu.Unlock()
	var out []invItem
	for _, it := range g.inv.Items {
		if kind == "" || it.Kind == kind {
			out = append(out, *it)
		}
	}
	sort.Slice(out, func(i, j int) bool { return invKey(out[i].Kind, out[i].ID) < invKey(out[j].Kind, out[j].ID) })
	return out
}

// inventoryItem returns one stored item and whether it is recorded at all.
func (g *Gateway) inventoryItem(kind, id string) (invItem, bool) {
	g.invMu.Lock()
	defer g.invMu.Unlock()
	it, ok := g.inv.Items[invKey(kind, id)]
	if !ok || it == nil {
		return invItem{}, false
	}
	return *it, true
}

// inventoryLastScan is the time of the last scan that wrote the stored inventory.
func (g *Gateway) inventoryLastScan() string {
	g.invMu.Lock()
	defer g.invMu.Unlock()
	return g.inv.LastScan
}

// inventoryIDs returns the ids of the stored items of a kind that are present.
func (g *Gateway) inventoryIDs(kind string) []string {
	var out []string
	for _, it := range g.inventoryItems(kind) {
		if it.State == "present" {
			out = append(out, it.ID)
		}
	}
	return out
}

// inventoryPresent counts the stored items of a kind that are present.
func (g *Gateway) inventoryPresent(kind string) (present, removed int, lastScan string) {
	for _, it := range g.inventoryItems(kind) {
		if it.State == "present" {
			present++
		} else {
			removed++
		}
	}
	g.invMu.Lock()
	lastScan = g.inv.LastScan
	g.invMu.Unlock()
	return
}

func (g *Gateway) registerInventory(mux *http.ServeMux) {
	mux.HandleFunc("/api/inventory", func(w http.ResponseWriter, r *http.Request) {
		g.invMu.Lock()
		meta := map[string]any{"last_scan": g.inv.LastScan, "reason": g.inv.Reason, "last_diff": g.inv.Last}
		g.invMu.Unlock()
		meta["items"] = g.inventoryItems("")
		meta["note"] = "ده الجرد المسجّل، مش قراءة جديدة. آخر فحص مكتوب فوق. للتحديث: POST /api/inventory/refresh"
		jsonOut(w, meta)
	})
	mux.HandleFunc("/api/inventory/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		d := g.inventoryRefresh("refresh")
		g.invMu.Lock()
		at := g.inv.LastScan
		g.invMu.Unlock()
		jsonOut(w, map[string]any{"ok": true, "last_scan": at, "diff": d})
	})
}
