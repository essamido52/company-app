package app

// C4: a web search tool for the model through one public source. It is OFF by
// default (opt-in), every answer is cached locally with its date, and nothing is
// fetched while the switch is off.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const scWebDefaultEndpoint = "https://ar.wikipedia.org/w/api.php"

type scWebConfig struct {
	Enabled    bool   `json:"enabled"`
	Endpoint   string `json:"endpoint"`
	MaxResults int    `json:"max_results"`
}

func scWebConfigPath(g *Gateway) string { return scDataFile(g, "websearch.json") }

func (g *Gateway) scWebCfg() scWebConfig {
	c := scWebConfig{Enabled: false, Endpoint: scWebDefaultEndpoint, MaxResults: 5}
	_ = readJSON(scWebConfigPath(g), &c)
	if c.MaxResults <= 0 || c.MaxResults > 10 {
		c.MaxResults = 5
	}
	if strings.TrimSpace(c.Endpoint) == "" {
		c.Endpoint = scWebDefaultEndpoint
	}
	return c
}

type scWebHit struct {
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	URL     string `json:"url"`
}

type scWebAnswer struct {
	OK      bool       `json:"ok"`
	Query   string     `json:"query"`
	Source  string     `json:"source,omitempty"`
	Cached  bool       `json:"cached"`
	At      string     `json:"at,omitempty"`
	Results []scWebHit `json:"results,omitempty"`
	Hint    string     `json:"hint,omitempty"`
}

type scWebCached struct {
	Query   string     `json:"query"`
	At      time.Time  `json:"at"`
	Results []scWebHit `json:"results"`
}

var scWebCache = struct {
	mu    sync.Mutex
	items map[string]scWebCached
	file  string
}{items: map[string]scWebCached{}}

var scTagRe = regexp.MustCompile(`<[^>]*>`)

// scStripTags turns the source's HTML snippet into plain text.
func scStripTags(s string) string {
	s = scTagRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "&quot;", `"`)
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	return strings.Join(strings.Fields(s), " ")
}

func scWebCacheKey(q string) string { return strings.ToLower(strings.Join(strings.Fields(q), " ")) }

// scWebCacheLoad reads the on-disk cache once per gateway data folder.
func scWebCacheLoad(g *Gateway) {
	file := scDataFile(g, "websearch-cache.json")
	scWebCache.mu.Lock()
	defer scWebCache.mu.Unlock()
	if scWebCache.file == file {
		return
	}
	scWebCache.items = map[string]scWebCached{}
	scWebCache.file = file
	var items map[string]scWebCached
	if err := readJSON(file, &items); err == nil && items != nil {
		scWebCache.items = items
	}
}

func scWebCachePut(g *Gateway, key string, c scWebCached) {
	scWebCacheLoad(g)
	scWebCache.mu.Lock()
	scWebCache.items[key] = c
	snapshot := make(map[string]scWebCached, len(scWebCache.items))
	for k, v := range scWebCache.items {
		snapshot[k] = v
	}
	file := scWebCache.file
	scWebCache.mu.Unlock()
	if len(snapshot) > 200 { // keep the cache small: drop the oldest half
		cut := time.Now().Add(-7 * 24 * time.Hour)
		for k, v := range snapshot {
			if v.At.Before(cut) {
				delete(snapshot, k)
			}
		}
	}
	_ = writeJSON(file, snapshot)
}

// scWebSearch answers one query. With the switch off it returns a neutral hint
// and makes no network call at all.
func scWebSearch(ctx context.Context, g *Gateway, query string, cfg scWebConfig) scWebAnswer {
	query = strings.TrimSpace(query)
	if query == "" {
		return scWebAnswer{Hint: "اكتب كلمة البحث الأول."}
	}
	if !cfg.Enabled {
		return scWebAnswer{Query: query, Hint: "البحث على الويب متوقف (opt-in). شغله من إعدادات البحث لو عايز الموديل يدور على النت، وبعدها كل نتيجة بتتخزن محليًا بتاريخها."}
	}
	scWebCacheLoad(g)
	key := scWebCacheKey(query)
	scWebCache.mu.Lock()
	cached, ok := scWebCache.items[key]
	scWebCache.mu.Unlock()
	if ok && g.now().Sub(cached.At) < 24*time.Hour {
		return scWebAnswer{OK: true, Query: query, Source: "cache", Cached: true, At: cached.At.Format("2006-01-02 15:04"), Results: cached.Results}
	}
	hits, err := scWebFetch(ctx, g, cfg, query)
	if err != nil {
		if ok { // a stale cache beats an error
			return scWebAnswer{OK: true, Query: query, Source: "cache", Cached: true, At: cached.At.Format("2006-01-02 15:04"), Results: cached.Results, Hint: "مقدرتش أجيب نتايج جديدة (" + redact(err.Error()) + ")، دي نتايج محفوظة من " + cached.At.Format("2006-01-02")}
		}
		return scWebAnswer{Query: query, Hint: "مقدرتش أوصل لمصدر البحث دلوقتي: " + redact(err.Error())}
	}
	scWebCachePut(g, key, scWebCached{Query: query, At: g.now(), Results: hits})
	return scWebAnswer{OK: true, Query: query, Source: "web", At: g.now().Format("2006-01-02 15:04"), Results: hits}
}

// scWebFetch calls the public source and parses its JSON.
func scWebFetch(ctx context.Context, g *Gateway, cfg scWebConfig, query string) ([]scWebHit, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" {
		return nil, errors.New("عنوان مصدر البحث مش سليم")
	}
	q := u.Query()
	q.Set("action", "query")
	q.Set("list", "search")
	q.Set("srsearch", query)
	q.Set("format", "json")
	q.Set("utf8", "1")
	q.Set("srlimit", strconv.Itoa(cfg.MaxResults))
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Zaynox-websearch/1.0")
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("مصدر البحث رد " + strconv.Itoa(resp.StatusCode))
	}
	var body struct {
		Query struct {
			Search []struct {
				Title   string `json:"title"`
				Snippet string `json:"snippet"`
			} `json:"search"`
		} `json:"query"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, errors.New("رد مصدر البحث مش مفهوم")
	}
	base := u.Scheme + "://" + u.Host
	out := make([]scWebHit, 0, len(body.Query.Search))
	for _, s := range body.Query.Search {
		out = append(out, scWebHit{
			Title:   s.Title,
			Snippet: scStripTags(s.Snippet),
			URL:     base + "/wiki/" + url.PathEscape(strings.ReplaceAll(s.Title, " ", "_")),
		})
	}
	return out, nil
}

func (g *Gateway) handleWebSearchSettings(w http.ResponseWriter, r *http.Request) {
	cfg := g.scWebCfg()
	if r.Method == "POST" {
		var in scWebConfig
		if !readJSONBody(w, r, &in) {
			return
		}
		if in.MaxResults <= 0 || in.MaxResults > 10 {
			in.MaxResults = 5
		}
		if strings.TrimSpace(in.Endpoint) == "" {
			in.Endpoint = scWebDefaultEndpoint
		}
		if err := writeJSON(scWebConfigPath(g), in); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ إعدادات البحث")
			return
		}
		cfg = in
	}
	out := map[string]any{"enabled": cfg.Enabled, "endpoint": cfg.Endpoint, "max_results": cfg.MaxResults}
	if !cfg.Enabled {
		out["hint"] = "البحث على الويب متوقف افتراضيًا. لما تشغله الموديل يقدر يدور على مصدر عام واحد، والنتايج بتتخزن محليًا بتاريخها."
	} else {
		out["hint"] = "البحث على الويب شغال على المصدر: " + cfg.Endpoint
	}
	jsonOut(w, out)
}

func (g *Gateway) handleWebSearch(w http.ResponseWriter, r *http.Request) {
	cfg := g.scWebCfg()
	var query string
	if r.Method == "POST" {
		var in struct {
			Query string `json:"query"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		query = in.Query
	} else {
		query = r.URL.Query().Get("query")
	}
	if strings.TrimSpace(query) == "" {
		jsonOut(w, scNeutral("اكتب كلمة البحث، أو شوف إعدادات البحث الأول.", "empty query"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	ans := scWebSearch(ctx, g, query, cfg)
	if ans.Hint != "" && !ans.OK {
		out := map[string]any{"ok": false, "hint": ans.Hint, "query": query}
		jsonOut(w, out)
		return
	}
	jsonOut(w, ans)
}
