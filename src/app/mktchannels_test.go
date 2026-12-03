package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mcWithEndpoints(t *testing.T, graph, tg, yt string) {
	old := mcEndpoints
	mcEndpoints.Graph, mcEndpoints.Telegram, mcEndpoints.YouTubeUpload = graph, tg, yt
	t.Cleanup(func() { mcEndpoints = old })
}

func TestMktChannelsOnlyFour(t *testing.T) {
	if len(mcSpecs) != 4 {
		t.Fatal(len(mcSpecs))
	}
	b, _ := json.Marshal(mcSpecs)
	posts, _ := mcGenerate("مشروع", "بيعمل حاجة", "https://example.com/r")
	b2, _ := json.Marshal(posts)
	all := strings.ToLower(string(b) + string(b2))
	if strings.Contains(all, "tik") {
		t.Fatal("unsupported channel present")
	}
	if len(posts) != 4 {
		t.Fatal(len(posts))
	}
	if e := mcCheck("x", mcPost{Text: "a"}); len(e) == 0 {
		t.Fatal("unknown channel accepted")
	}
}

func TestMktGenerateArabicAndValid(t *testing.T) {
	posts, err := mcGenerate("رفيق", "برنامج بيبني مشاريع بالذكاء الاصطناعي", "https://example.com/rel")
	if err != nil {
		t.Fatal(err)
	}
	for id, p := range posts {
		if !strings.Contains(p.Text, "رفيق") {
			t.Fatal(id)
		}
		if e := mcCheck(id, p); len(e) != 0 {
			t.Fatal(id, e)
		}
	}
	if !strings.Contains(posts["telegram"].Text, "https://example.com/rel") {
		t.Fatal("link missing")
	}
	if strings.Contains(posts["instagram"].Text, "https://") {
		t.Fatal("instagram caption must not carry a dead link")
	}
	if _, err := mcGenerate("", "x", ""); err == nil {
		t.Fatal("empty name accepted")
	}
	if _, err := mcGenerate("a", "b", "http://insecure"); err == nil {
		t.Fatal("http link accepted")
	}
}

func TestMktCheckLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ا", n) }
	if e := mcCheck("telegram", mcPost{Text: long(4096)}); len(e) != 0 {
		t.Fatal(e)
	}
	if e := mcCheck("telegram", mcPost{Text: long(4097)}); len(e) == 0 {
		t.Fatal("telegram over limit accepted")
	}
	if e := mcCheck("instagram", mcPost{Text: long(2201)}); len(e) == 0 {
		t.Fatal("instagram over limit accepted")
	}
	tags := make([]string, 31)
	for i := range tags {
		tags[i] = "#t"
	}
	if e := mcCheck("instagram", mcPost{Text: "x", Hashtags: tags}); len(e) == 0 {
		t.Fatal("31 hashtags accepted")
	}
	if e := mcCheck("facebook", mcPost{Text: long(63207)}); len(e) == 0 {
		t.Fatal("facebook over limit accepted")
	}
	// youtube: description limit is in bytes, Arabic letters are 2 bytes each
	if e := mcCheck("youtube", mcPost{Title: "عنوان", Text: long(2501)}); len(e) == 0 {
		t.Fatal("youtube byte limit not enforced")
	}
	if e := mcCheck("youtube", mcPost{Title: "عنوان", Text: long(2500)}); len(e) != 0 {
		t.Fatal(e)
	}
	if e := mcCheck("youtube", mcPost{Title: long(101), Text: "x"}); len(e) == 0 {
		t.Fatal("title over 100 accepted")
	}
	if e := mcCheck("youtube", mcPost{Title: "a<b", Text: "x"}); len(e) == 0 {
		t.Fatal("< accepted")
	}
	if e := mcCheck("telegram", mcPost{Text: "  "}); len(e) == 0 {
		t.Fatal("empty accepted")
	}
}

func TestMktPublishTelegram(t *testing.T) {
	var path string
	var form url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		form, _ = url.ParseQuery(string(b))
		w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	defer srv.Close()
	mcWithEndpoints(t, "", srv.URL, "")
	res := mcPublish(mcPublishReq{Channel: "telegram", Post: mcPost{Text: "أهلا"}, Creds: mcCreds{BotToken: "123:SECRET", ChatID: "@ch"}})
	if !res.OK || res.ID != "77" || path != "/bot123:SECRET/sendMessage" || form.Get("chat_id") != "@ch" || form.Get("text") != "أهلا" {
		t.Fatalf("%+v %s %v", res, path, form)
	}
}

func TestMktPublishFacebookAndErrorScrub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/PAGE1/feed" || r.Header.Get("Authorization") != "Bearer TOK" {
			w.WriteHeader(404)
			return
		}
		r.ParseForm()
		if r.Form.Get("link") == "" {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"bad token TOK"}}`))
			return
		}
		w.Write([]byte(`{"id":"PAGE1_9"}`))
	}))
	defer srv.Close()
	mcWithEndpoints(t, srv.URL, "", "")
	c := mcCreds{PageID: "PAGE1", AccessToken: "TOK"}
	res := mcPublish(mcPublishReq{Channel: "facebook", Post: mcPost{Text: "x"}, Link: "https://e.com/a", Creds: c})
	if !res.OK || res.ID != "PAGE1_9" {
		t.Fatalf("%+v", res)
	}
	res = mcPublish(mcPublishReq{Channel: "facebook", Post: mcPost{Text: "x"}, Creds: c})
	if res.OK || len(res.Errors) == 0 || strings.Contains(strings.Join(res.Errors, ""), "TOK") {
		t.Fatalf("token leaked or no error: %+v", res)
	}
}

func TestMktPublishInstagramTwoStep(t *testing.T) {
	var steps []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		steps = append(steps, r.URL.Path)
		r.ParseForm()
		if strings.HasSuffix(r.URL.Path, "/media") {
			if r.Form.Get("image_url") == "" || r.Form.Get("caption") == "" {
				w.WriteHeader(400)
				return
			}
			w.Write([]byte(`{"id":"C1"}`))
			return
		}
		if r.Form.Get("creation_id") != "C1" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"id":"M1"}`))
	}))
	defer srv.Close()
	mcWithEndpoints(t, srv.URL, "", "")
	c := mcCreds{IGUserID: "IG", AccessToken: "T"}
	res := mcPublish(mcPublishReq{Channel: "instagram", Post: mcPost{Text: "x"}, ImageURL: "https://e.com/i.jpg", Creds: c})
	if !res.OK || res.ID != "M1" || len(steps) != 2 || steps[0] != "/IG/media" || steps[1] != "/IG/media_publish" {
		t.Fatalf("%+v %v", res, steps)
	}
	res = mcPublish(mcPublishReq{Channel: "instagram", Post: mcPost{Text: "x"}, Creds: c})
	if res.OK {
		t.Fatal("instagram without image accepted")
	}
}

func TestMktPublishYouTubeResumable(t *testing.T) {
	var up []byte
	var meta map[string]any
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer YT" {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if r.Method == "POST" {
			json.Unmarshal(b, &meta)
			w.Header().Set("Location", srv.URL+"/session1")
			return
		}
		up = b
		w.Write([]byte(`{"id":"VID9"}`))
	}))
	defer srv.Close()
	mcWithEndpoints(t, "", "", srv.URL)
	dir := t.TempDir()
	vid := filepath.Join(dir, "a.mp4")
	os.WriteFile(vid, []byte("fakevideobytes"), 0o644)
	rq := mcPublishReq{Channel: "youtube", Post: mcPost{Title: "عنوان", Text: "وصف"}, VideoPath: vid, Creds: mcCreds{AccessToken: "YT"}}
	res := mcPublish(rq)
	if !res.OK || res.ID != "VID9" || !bytes.Equal(up, []byte("fakevideobytes")) {
		t.Fatalf("%+v", res)
	}
	st := meta["status"].(map[string]any)
	if st["privacyStatus"] != "private" {
		t.Fatal("must upload private")
	}
	rq.VideoPath = filepath.Join(dir, "x.txt")
	if mcPublish(rq).OK {
		t.Fatal("non-video accepted")
	}
}

func TestMktPublishRefusesBrokenPostBeforeNetwork(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	mcWithEndpoints(t, "", srv.URL, "")
	res := mcPublish(mcPublishReq{Channel: "telegram", Post: mcPost{Text: strings.Repeat("ا", 5000)}, Creds: mcCreds{BotToken: "b", ChatID: "c"}})
	if res.OK || called {
		t.Fatal("over-limit post reached the network")
	}
	res = mcPublish(mcPublishReq{Channel: "telegram", Post: mcPost{Text: "x"}})
	if res.OK || len(res.Errors) == 0 {
		t.Fatal("missing creds accepted")
	}
}

func TestMktHTTPEndpoints(t *testing.T) {
	g := testGW(t)
	mux := http.NewServeMux()
	g.registerMktChannels(mux)
	post := func(p string, v any) (int, map[string]any) {
		b, _ := json.Marshal(v)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", p, bytes.NewReader(b)))
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/d/mktchannels", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "telegram") {
		t.Fatal(rec.Body.String())
	}
	code, m := post("/api/d/mktchannels/generate", map[string]string{"name": "رفيق", "what": "بيبني مشاريع", "link": "https://e.com/r"})
	if code != 200 || m["posts"] == nil {
		t.Fatal(code, m)
	}
	code, m = post("/api/d/mktchannels/check", map[string]any{"channel": "telegram", "post": map[string]string{"text": strings.Repeat("ا", 4097)}})
	if code != 200 || m["ok"] != false {
		t.Fatal(m)
	}
	code, _ = post("/api/d/mktchannels/publish", map[string]any{"channel": "telegram", "post": map[string]string{"text": "x"}, "credentials": map[string]string{"bot_token": "b", "chat_id": "c"}})
	if code != 400 {
		t.Fatal("publish without confirm must be refused", code)
	}
}
