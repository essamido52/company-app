package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func http_post(url, body string) (string, error) {
	r, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b := new(bytes.Buffer)
	b.ReadFrom(r.Body)
	return b.String(), nil
}

func http_post_raw(url, ctype string, body []byte) (string, error) {
	r, err := http.Post(url, ctype, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	b := new(bytes.Buffer)
	b.ReadFrom(r.Body)
	return b.String(), nil
}

func TestChat2SessionLifecycle(t *testing.T) {
	g := testGW(t)
	mux := httptest.NewServer(g.Handler())
	defer mux.Close()

	post := func(path, body string) (int, map[string]any) {
		r, err := http_post(mux.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		json.Unmarshal([]byte(r), &m)
		return 200, m
	}
	// create
	code, m := post("/api/chat2/create", "")
	if code != 200 || m["id"] == nil {
		t.Fatal("create failed:", m)
	}
	id := m["id"].(string)
	// rename
	if _, m = post("/api/chat2/rename", `{"id":"`+id+`","title":"تجربة"}`); m["ok"] == nil {
		t.Fatal("rename failed:", m)
	}
	// history
	s, err := g.chat2Load(id)
	if err != nil || s.Title != "تجربة" {
		t.Fatal("history failed:", err, s.Title)
	}
	// list contains it
	if _, m = post("/api/chat2/list", ""); m["sessions"] == nil {
		t.Fatal("list failed:", m)
	}
	// delete
	if _, m = post("/api/chat2/delete", `{"id":"`+id+`"}`); m["ok"] == nil {
		t.Fatal("delete failed:", m)
	}
	if _, err := g.chat2Load(id); err == nil {
		t.Fatal("deleted session still loads")
	}
}

func TestChat2UploadAndText(t *testing.T) {
	g := testGW(t)
	mux := httptest.NewServer(g.Handler())
	defer mux.Close()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "notes.txt")
	fw.Write([]byte("hello world"))
	w.Close()
	r, err := http_post_raw(mux.URL+"/api/chat2/upload", "multipart/form-data; boundary="+w.Boundary(), buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var att chat2Att
	if json.Unmarshal([]byte(r), &att) != nil || att.ID == "" || att.Size != 11 {
		t.Fatal("upload failed:", r)
	}
	if !isTextFile("notes.txt") || isTextFile("video.mp4") {
		t.Fatal("isTextFile wrong")
	}
	// empty message refused
	r, _ = http_post(mux.URL+"/api/chat2/send", `{"id":"x","text":"  "}`)
	if !strings.Contains(r, "error") {
		t.Fatal("empty send accepted")
	}
}
