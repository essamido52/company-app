package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Marketing phases 1-2, end to end: a real page served by the preview server is
// counted as a view, downloads are counted separately, pages nobody opened show
// up as never-viewed, and the SEO check reads the real HTML files.
func TestMarketingAnalyticsAndSEO(t *testing.T) {
	g := testGW(t)
	mem, err := OpenMemory(g.P.Data())
	if err != nil {
		t.Fatal(err)
	}
	g.Mem = mem
	defer mem.Close()

	dir := filepath.Join(g.P.Root, "projects", "shop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := `<!doctype html><html lang="ar"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>متجري</title><meta name="description" content="متجر مصري"></head><body><h1>أهلا</h1><img src="a.png" alt="شعار"></body></html>`
	bad := `<html><head></head><body><h1>أول</h1><h1>تاني</h1><img src="b.png"></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "about.html"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/preview/", g.handlePreview)
	g.registerMarketing(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	get := func(path string) (int, []byte) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b []byte
		b = make([]byte, 0)
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			b = append(b, buf[:n]...)
			if err != nil {
				break
			}
		}
		return resp.StatusCode, b
	}

	// two page views and one file download, all real requests through the server
	if code, _ := get("/preview/shop/index.html"); code != 200 {
		t.Fatalf("index page not served: %d", code)
	}
	if code, _ := get("/preview/shop/index.html"); code != 200 {
		t.Fatalf("index page not served: %d", code)
	}
	if code, _ := get("/preview/shop/app.js"); code != 200 {
		t.Fatalf("file not served: %d", code)
	}

	// view logging is async; wait for it to land, never assume
	deadline := time.Now().Add(5 * time.Second)
	for {
		stats := g.Mem.ViewStats("shop")
		var pages, downloads int
		for _, v := range stats {
			if v.Kind == "page" && v.Path == "index.html" {
				pages = v.Views
			}
			if v.Kind == "file" && v.Path == "app.js" {
				downloads = v.Views
			}
		}
		if pages == 2 && downloads == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("views not logged: stats=%+v", stats)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// stats endpoint: real numbers plus about.html as never-viewed
	code, body := get("/api/marketing/stats?project=shop")
	if code != 200 {
		t.Fatalf("stats endpoint: %d", code)
	}
	var stats map[string]any
	if err := json.Unmarshal(body, &stats); err != nil {
		t.Fatal(err)
	}
	if int(stats["total_views"].(float64)) != 3 || int(stats["downloads"].(float64)) != 1 {
		t.Fatalf("wrong stats: %v", stats)
	}
	never, _ := stats["never_viewed"].([]any)
	if len(never) != 1 || never[0] != "about.html" {
		t.Fatalf("never_viewed must be about.html only: %v", never)
	}

	// seo endpoint: good file scores high, bad file lists its real problems
	code, body = get("/api/marketing/seo?project=shop")
	if code != 200 {
		t.Fatalf("seo endpoint: %d", code)
	}
	var seo map[string]any
	if err := json.Unmarshal(body, &seo); err != nil {
		t.Fatal(err)
	}
	files, _ := seo["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("want 2 files checked, got %v", seo)
	}
	byName := map[string]map[string]any{}
	for _, f := range files {
		fm := f.(map[string]any)
		byName[fm["file"].(string)] = fm
	}
	if int(byName["index.html"]["score"].(float64)) != 100 {
		t.Fatalf("good page must score 100: %v", byName["index.html"])
	}
	issues, _ := byName["about.html"]["issues"].([]any)
	if len(issues) < 4 { // no title, no meta description, 2 h1, img without alt, no lang, no viewport
		t.Fatalf("bad page must report its problems: %v", byName["about.html"])
	}
	if int(byName["about.html"]["score"].(float64)) >= 80 {
		t.Fatalf("bad page must score low: %v", byName["about.html"])
	}
}
