package app

// Catalog: the expandable registry of providers, local tools and design-idea
// sources. Mo's standing rule: lists grow over time with no fixed count. The
// catalog ships embedded and is extended from data/catalog.json, which the
// update loop refreshes from the release repo (best effort, ETag-cached).

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type catalogEntry struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // "API مباشرة" / "تنزيل على الجهاز" / "فكرة تصميم"
	How  string `json:"how"`
	URL  string `json:"url,omitempty"`
}

type catalog struct {
	Entries []catalogEntry `json:"entries"`
}

func (p Paths) Catalog() string { return filepath.Join(p.Data(), "catalog.json") }

// loadCatalog reads the user/repo-refreshed catalog file. Returns nil if absent.
func (g *Gateway) loadCatalog() *catalog {
	var c catalog
	if readJSON(g.P.Catalog(), &c) != nil || len(c.Entries) == 0 {
		return nil
	}
	return &c
}

// refreshCatalog fetches the catalog from the release repo with an ETag
// conditional request; on 304 or any failure the current file stays. Code path
// is tested against a local server; the production URL is the same repo that
// ships the app updates.
func (g *Gateway) refreshCatalog(cfg UpdateConfig) {
	etag := ""
	if b, err := os.ReadFile(g.P.Catalog() + ".etag"); err == nil {
		etag = string(b)
	}
	req, _ := http.NewRequest("GET", cfg.WebBase+"/raw/"+cfg.Repo+"/main/catalog/catalog.json", nil)
	req.Header.Set("User-Agent", "CompanyApp-updater")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := (&http.Client{Timeout: updCheckTimeout, Transport: updTransport}).Do(req)
	if err != nil || resp.StatusCode == http.StatusNotModified {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return
	}
	var c catalog
	if json.NewDecoder(resp.Body).Decode(&c) != nil || len(c.Entries) == 0 {
		return
	}
	_ = writeJSON(g.P.Catalog(), &c)
	if et := resp.Header.Get("ETag"); et != "" {
		os.WriteFile(g.P.Catalog()+".etag", []byte(et), 0o644)
	}
}

// catalogSuggestions turns catalog entries into suggestion rows. Catalog
// entries extend the embedded lists; duplicates by name are skipped.
func (g *Gateway) catalogSuggestions(seen map[string]bool) []suggestion {
	c := g.loadCatalog()
	if c == nil {
		return nil
	}
	var out []suggestion
	for _, e := range c.Entries {
		if e.Name == "" || seen[e.Name] {
			continue
		}
		seen[e.Name] = true
		st := "مش متظبط"
		if e.Kind == "فكرة تصميم" {
			st = "للاطلاع"
		}
		how := e.How
		if e.URL != "" {
			how = how + " — " + e.URL
		}
		out = append(out, suggestion{Name: e.Name, Kind: e.Kind, Status: st, How: how})
	}
	return out
}

var _ = time.Now // keep time import if unused after edits
