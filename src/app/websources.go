package app

// H4-2: web search with sources (بحث ويب مع مصادر). Keyless public source
// (MediaWiki API), opt-in and OFF by default. The on/off switch is stream C's
// settings file (g.scWebCfg, toggled at /api/websearch/settings) so the app has
// exactly one switch for web search. Compared to stream C's webtool.go this
// adds: canonical result URLs from the API, numbered sources, a summary where
// every sentence ends with its source number [n], an append-only cache in
// data/webcache.jsonl with the fetch date on every entry, and a status
// endpoint. No network call happens while the switch is off.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	h4WebCacheName  = "webcache.jsonl"
	h4WebFreshFor   = 24 * time.Hour
	h4WebSnippetMax = 400  // runes kept per source snippet
	h4WebSummaryMax = 1200 // runes kept for the numbered summary
)

type h4WebSource struct {
	Num     int    `json:"num"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

type h4WebAnswer struct {
	OK      bool          `json:"ok"`
	Query   string        `json:"query"`
	Cached  bool          `json:"cached,omitempty"`
	At      string        `json:"at,omitempty"` // fetch date of the results being shown
	Summary string        `json:"summary,omitempty"`
	Sources []h4WebSource `json:"sources,omitempty"`
	Hint    string        `json:"hint,omitempty"`
}

// h4WebCacheEntry is one line of data/webcache.jsonl.
type h4WebCacheEntry struct {
	Query   string        `json:"query"`
	At      time.Time     `json:"at"`
	Summary string        `json:"summary"`
	Sources []h4WebSource `json:"sources"`
}

var h4WebCacheMu sync.Mutex

func h4WebCachePath(g *Gateway) string { return scDataFile(g, h4WebCacheName) }

// h4WebCacheRead loads the jsonl cache; the newest line for a query wins.
func h4WebCacheRead(g *Gateway) map[string]h4WebCacheEntry {
	out := map[string]h4WebCacheEntry{}
	f, err := os.Open(h4WebCachePath(g))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e h4WebCacheEntry
		if json.Unmarshal([]byte(line), &e) != nil || e.Query == "" {
			continue
		}
		key := scWebCacheKey(e.Query)
		if prev, ok := out[key]; !ok || e.At.After(prev.At) {
			out[key] = e
		}
	}
	return out
}

// h4WebCacheAppend adds one fetch to the jsonl cache with its date.
func h4WebCacheAppend(g *Gateway, e h4WebCacheEntry) error {
	h4WebCacheMu.Lock()
	defer h4WebCacheMu.Unlock()
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(h4WebCachePath(g), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}

// h4WebSearch answers one query with numbered sources. With the switch off it
// returns a neutral hint and makes no network call at all.
func h4WebSearch(ctx context.Context, g *Gateway, query string, cfg scWebConfig) h4WebAnswer {
	query = strings.TrimSpace(query)
	if query == "" {
		return h4WebAnswer{Hint: "اكتب كلمة البحث الأول."}
	}
	if !cfg.Enabled {
		return h4WebAnswer{Query: query, Hint: "البحث بالمصادر متوقف (opt-in). شغله من إعدادات البحث /api/websearch/settings، وكل نتيجة بتتخزن في data/webcache.jsonl بتاريخها."}
	}
	h4WebCacheMu.Lock()
	cache := h4WebCacheRead(g)
	h4WebCacheMu.Unlock()
	key := scWebCacheKey(query)
	cached, ok := cache[key]
	if ok && g.now().Sub(cached.At) < h4WebFreshFor {
		return h4WebAnswer{OK: true, Query: query, Cached: true, At: cached.At.Format("2006-01-02 15:04"), Summary: cached.Summary, Sources: cached.Sources}
	}
	sources, err := h4WikiSources(ctx, g, cfg, query)
	if err != nil {
		if ok { // a stale cache beats an error
			return h4WebAnswer{OK: true, Query: query, Cached: true, At: cached.At.Format("2006-01-02 15:04"), Summary: cached.Summary, Sources: cached.Sources, Hint: "مقدرتش أجيب نتايج جديدة دلوقتي، دي نتايج محفوظة من " + cached.At.Format("2006-01-02")}
		}
		return h4WebAnswer{Query: query, Hint: "مفيش نت أو مصدر البحث مش متاح دلوقتي. جرب تاني بعد شوية."}
	}
	summary := h4Summarize(sources)
	_ = h4WebCacheAppend(g, h4WebCacheEntry{Query: query, At: g.now(), Summary: summary, Sources: sources})
	return h4WebAnswer{OK: true, Query: query, At: g.now().Format("2006-01-02 15:04"), Summary: summary, Sources: sources}
}

// h4WikiSources calls the keyless MediaWiki search API and returns numbered
// sources with their canonical URLs.
func h4WikiSources(ctx context.Context, g *Gateway, cfg scWebConfig, query string) ([]h4WebSource, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" {
		return nil, errors.New("عنوان مصدر البحث مش سليم")
	}
	limit := cfg.MaxResults
	if limit <= 0 || limit > 10 {
		limit = 5
	}
	q := u.Query()
	q.Set("action", "query")
	q.Set("generator", "search")
	q.Set("gsrsearch", query)
	q.Set("gsrlimit", strconv.Itoa(limit))
	q.Set("prop", "extracts|info")
	q.Set("exintro", "1")
	q.Set("explaintext", "1")
	q.Set("inprop", "url")
	q.Set("format", "json")
	q.Set("utf8", "1")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Zaynox-websources/1.0")
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("مصدر البحث رد " + strconv.Itoa(resp.StatusCode))
	}
	return h4ParseWikiPages(resp)
}

// h4WikiPage is one page in the MediaWiki search response.
type h4WikiPage struct {
	Title   string `json:"title"`
	Index   int    `json:"index"`
	Extract string `json:"extract"`
	FullURL string `json:"fullurl"`
}

// h4ParseWikiPages decodes the API body and orders pages by search rank.
func h4ParseWikiPages(resp *http.Response) ([]h4WebSource, error) {
	var body struct {
		Query struct {
			Pages map[string]h4WikiPage `json:"pages"`
		} `json:"query"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, errors.New("رد مصدر البحث مش مفهوم")
	}
	pages := make([]h4WikiPage, 0, len(body.Query.Pages))
	for _, p := range body.Query.Pages {
		pages = append(pages, p)
	}
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })
	out := make([]h4WebSource, 0, len(pages))
	for i, p := range pages {
		snip := strings.Join(strings.Fields(p.Extract), " ")
		if utf8.RuneCountInString(snip) > h4WebSnippetMax {
			snip = string([]rune(snip)[:h4WebSnippetMax]) + "…"
		}
		out = append(out, h4WebSource{Num: i + 1, Title: p.Title, URL: p.FullURL, Snippet: snip})
	}
	return out, nil
}

// h4Sentences splits text after sentence-ending punctuation (Arabic and
// English), keeping the delimiter on the sentence.
func h4Sentences(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		if r == '.' || r == '!' || r == '?' || r == '؟' {
			out = append(out, strings.TrimSpace(s[start:i+1]))
			start = i + 1
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

// h4Summarize builds the numbered summary: every sentence carries the number
// of the source it came from, like "... سريعة وسهلة [1]".
func h4Summarize(sources []h4WebSource) string {
	var sb strings.Builder
	for _, src := range sources {
		for _, sent := range h4Sentences(src.Snippet) {
			line := sent + " [" + strconv.Itoa(src.Num) + "]"
			if utf8.RuneCountInString(sb.String())+utf8.RuneCountInString(line)+1 > h4WebSummaryMax {
				return strings.TrimRight(sb.String(), "\n")
			}
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

// handleH4WebSearch serves GET /api/websearch?q=... with the upgraded
// numbered-sources answer.
func (g *Gateway) handleH4WebSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if strings.TrimSpace(query) == "" {
		query = r.URL.Query().Get("query") // stream C's old param, tolerated
	}
	if strings.TrimSpace(query) == "" {
		jsonOut(w, scNeutral("اكتب كلمة البحث بعد ?q= في اللينك.", "empty query"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	jsonOut(w, h4WebSearch(ctx, g, query, g.scWebCfg()))
}

// handleH4WebSearchStatus reports the switch, the source and the cache state.
func (g *Gateway) handleH4WebSearchStatus(w http.ResponseWriter, r *http.Request) {
	cfg := g.scWebCfg()
	cache := h4WebCacheRead(g)
	last := ""
	for _, e := range cache {
		if e.At.Format("2006-01-02 15:04") > last {
			last = e.At.Format("2006-01-02 15:04")
		}
	}
	hint := "البحث بالمصادر شغال على: " + cfg.Endpoint
	if !cfg.Enabled {
		hint = "البحث بالمصادر متوقف افتراضيًا (opt-in). شغله من /api/websearch/settings وكل نتيجة بتتخزن محليًا بتاريخها."
	}
	jsonOut(w, map[string]any{
		"ok":            true,
		"enabled":       cfg.Enabled,
		"endpoint":      cfg.Endpoint,
		"cache_file":    "data/" + h4WebCacheName,
		"cache_entries": len(cache),
		"last_fetch":    last,
		"hint":          hint,
	})
}
