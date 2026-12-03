package app

// Stream F8: docslookup. Inspired by Context7. Fetches library documentation
// ONLY when the owner opted in (off by default). Only the library name is sent.
// Results are cached locally with the source URL and fetch date, so a repeat
// lookup (or an offline one) is served from the cache.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var docsBase = "https://context7.com/api/v1"

var docsNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@/\-]{0,79}$`)

type DocsEntry struct {
	Library   string `json:"library"`
	Source    string `json:"source"`
	FetchedAt string `json:"fetched_at"`
	Text      string `json:"text"`
}

type DocsResult struct {
	OK     bool       `json:"ok"`
	Hint   string     `json:"hint,omitempty"`
	Cached bool       `json:"cached"`
	Entry  *DocsEntry `json:"entry,omitempty"`
}

func (g *Gateway) docsCachePath(lib string) string {
	safe := strings.NewReplacer("/", "__", "@", "_at_").Replace(strings.ToLower(lib))
	return filepath.Join(g.P.Data(), "docs-cache", safe+".json")
}

func (g *Gateway) docsReadCache(lib string) *DocsEntry {
	b, err := os.ReadFile(g.docsCachePath(lib))
	if err != nil {
		return nil
	}
	var e DocsEntry
	if json.Unmarshal(b, &e) != nil || e.Text == "" {
		return nil
	}
	return &e
}

func (g *Gateway) docsFetch(ctx context.Context, lib string) (*DocsEntry, error) {
	c := g.depsClient()
	get := func(u string) ([]byte, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("السيرفر رجّع %d", resp.StatusCode)
		}
		return b, nil
	}
	sb, err := get(docsBase + "/search?query=" + url.QueryEscape(lib))
	if err != nil {
		return nil, err
	}
	var sr struct {
		Results []struct {
			ID string `json:"id"`
		} `json:"results"`
	}
	if json.Unmarshal(sb, &sr) != nil || len(sr.Results) == 0 || sr.Results[0].ID == "" {
		return nil, fmt.Errorf("مفيش توثيق للمكتبة دي")
	}
	src := docsBase + "/" + strings.TrimPrefix(sr.Results[0].ID, "/") + "?type=txt"
	tb, err := get(src)
	if err != nil {
		return nil, err
	}
	txt := strings.TrimSpace(string(tb))
	if txt == "" {
		return nil, fmt.Errorf("التوثيق فاضي")
	}
	return &DocsEntry{Library: lib, Source: src, FetchedAt: g.fNow().Format(time.RFC3339), Text: txt}, nil
}

// DocsLookup serves the cache first. Network only when opted in and not cached (or refresh).
func (g *Gateway) DocsLookup(ctx context.Context, lib string, refresh bool) DocsResult {
	lib = strings.TrimSpace(lib)
	if !docsNameRe.MatchString(lib) {
		return DocsResult{Hint: "اكتب اسم المكتبة بس (حروف وأرقام ونقطة وشرطة)، مثال: react أو gorilla/mux."}
	}
	if e := g.docsReadCache(lib); e != nil && !refresh {
		return DocsResult{OK: true, Cached: true, Entry: e}
	}
	if !g.fOptin("docslookup") {
		return DocsResult{Hint: "جلب التوثيق من النت مقفول عندك وده الوضع الطبيعي. لو عايزه، فعّله من POST /api/f/optin بـ feature=docslookup. هيبعت اسم المكتبة بس."}
	}
	e, err := g.docsFetch(ctx, lib)
	if err != nil {
		if old := g.docsReadCache(lib); old != nil {
			return DocsResult{OK: true, Cached: true, Entry: old, Hint: "النت مش متاح دلوقتي فعرضنا النسخة المحفوظة (" + old.FetchedAt + ")."}
		}
		return DocsResult{Hint: "مقدرناش نجيب التوثيق دلوقتي (" + err.Error() + "). جرب تاني بعدين."}
	}
	if err := os.MkdirAll(filepath.Dir(g.docsCachePath(lib)), 0o755); err == nil {
		b, _ := json.MarshalIndent(e, "", "  ")
		os.WriteFile(g.docsCachePath(lib), b, 0o644)
	}
	return DocsResult{OK: true, Entry: e}
}

func (g *Gateway) registerDocslookup(mux *http.ServeMux) {
	mux.HandleFunc("/api/docslookup", func(w http.ResponseWriter, r *http.Request) {
		res := g.DocsLookup(r.Context(), r.URL.Query().Get("library"), r.URL.Query().Get("refresh") == "1")
		jsonOut(w, res)
	})
}
