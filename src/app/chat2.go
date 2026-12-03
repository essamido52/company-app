package app

// chat2.go: the ChatGPT-style general chat (Zaynox stage 2). Independent of the
// project/company chat: sessions stored as JSON under data/chats/, uploads under
// data/uploads/ (up to 500MB each). Text attachments join the model context.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const maxUploadBytes = 500 << 20 // 500MB, per Mo's spec

type chat2Att struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type chat2Msg struct {
	Who  string     `json:"who"` // "user" or "assistant"
	Text string     `json:"text"`
	Ts   string     `json:"ts"`
	Atts []chat2Att `json:"atts,omitempty"`
}

type chat2Session struct {
	ID    string     `json:"id"`
	Title string     `json:"title"`
	Ts    string     `json:"ts"`
	Msgs  []chat2Msg `json:"msgs"`
}

func (g *Gateway) chatsDir() string   { return filepath.Join(g.P.Data(), "chats") }
func (g *Gateway) uploadsDir() string { return filepath.Join(g.P.Data(), "uploads") }

func (g *Gateway) chat2Path(id string) string {
	return filepath.Join(g.chatsDir(), filepath.Base(id)+".json")
}

func (g *Gateway) chat2Load(id string) (*chat2Session, error) {
	b, err := os.ReadFile(g.chat2Path(id))
	if err != nil {
		return nil, errors.New("المحادثة مش موجودة")
	}
	var s chat2Session
	if json.Unmarshal(b, &s) != nil {
		return nil, errors.New("ملف المحادثة بايظ")
	}
	return &s, nil
}

func (g *Gateway) chat2Save(s *chat2Session) error {
	os.MkdirAll(g.chatsDir(), 0o755)
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(g.chat2Path(s.ID), b, 0o600)
}

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (g *Gateway) registerChat2(mux *http.ServeMux) {
	mux.HandleFunc("/chat", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(chat2HTML)
	})

	mux.HandleFunc("/api/chat2/list", func(w http.ResponseWriter, r *http.Request) {
		os.MkdirAll(g.chatsDir(), 0o755)
		ents, _ := os.ReadDir(g.chatsDir())
		var out []*chat2Session
		for _, e := range ents {
			if s, err := g.chat2Load(strings.TrimSuffix(e.Name(), ".json")); err == nil {
				s.Msgs = nil
				out = append(out, s)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Ts > out[j].Ts })
		if out == nil {
			out = []*chat2Session{}
		}
		jsonOut(w, map[string]any{"sessions": out})
	})

	mux.HandleFunc("/api/chat2/create", func(w http.ResponseWriter, r *http.Request) {
		s := &chat2Session{ID: newID(), Title: "محادثة جديدة", Ts: time.Now().Format(time.RFC3339)}
		if err := g.chat2Save(s); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, s)
	})

	mux.HandleFunc("/api/chat2/history", func(w http.ResponseWriter, r *http.Request) {
		s, err := g.chat2Load(r.URL.Query().Get("id"))
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		jsonOut(w, s)
	})

	mux.HandleFunc("/api/chat2/rename", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Title string }
		if !readJSONBody(w, r, &in) {
			return
		}
		s, err := g.chat2Load(in.ID)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		if t := strings.TrimSpace(in.Title); t != "" {
			s.Title = t
		}
		g.chat2Save(s)
		jsonOut(w, map[string]string{"ok": "اتغير"})
	})

	mux.HandleFunc("/api/chat2/delete", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		if !readJSONBody(w, r, &in) {
			return
		}
		os.Remove(g.chat2Path(in.ID))
		jsonOut(w, map[string]string{"ok": "اتمسحت"})
	})

	// upload: one file per request, streamed to disk, 500MB cap
	mux.HandleFunc("/api/chat2/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+1<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeErr(w, 400, "الملف كبير أوي أو مش مقروء (الحد 500MB)")
			return
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, 400, "مفيش ملف")
			return
		}
		defer f.Close()
		id := newID()
		os.MkdirAll(g.uploadsDir(), 0o755)
		dst := filepath.Join(g.uploadsDir(), id)
		out, err := os.Create(dst)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		n, err := io.Copy(out, f)
		out.Close()
		if err != nil {
			os.Remove(dst)
			writeErr(w, 500, "الرفع وقف في النص")
			return
		}
		jsonOut(w, chat2Att{ID: id, Name: filepath.Base(hdr.Filename), Size: n})
	})

	// file: serves an uploaded attachment back
	mux.HandleFunc("/api/chat2/file", func(w http.ResponseWriter, r *http.Request) {
		id := filepath.Base(r.URL.Query().Get("id"))
		http.ServeFile(w, r, filepath.Join(g.uploadsDir(), id))
	})

	mux.HandleFunc("/api/chat2/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID    string
			Text  string
			Model string
			Atts  []chat2Att
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		in.Text = strings.TrimSpace(in.Text)
		if in.Text == "" && len(in.Atts) == 0 {
			writeErr(w, 400, "اكتب حاجة أو ارفع ملف")
			return
		}
		s, err := g.chat2Load(in.ID)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		// attachments: text files join the context (capped); others are named
		var ctxAdd []string
		for _, a := range in.Atts {
			p := filepath.Join(g.uploadsDir(), filepath.Base(a.ID))
			if isTextFile(a.Name) && a.Size < 512<<10 {
				if b, err := os.ReadFile(p); err == nil {
					small, _, _ := g.compressAndLog("file:"+a.Name, string(b), fileCtxMaxChars)
					ctxAdd = append(ctxAdd, "ملف مرفوع "+a.Name+":\n```\n"+small+"\n```")
					continue
				}
			}
			ctxAdd = append(ctxAdd, fmt.Sprintf("ملف مرفوع: %s (%d ميجا تقريبا، نوعه مش نصي فمش هتقراه الموديلات المجانية)", a.Name, a.Size>>20))
		}
		userText := in.Text
		if len(ctxAdd) > 0 {
			userText = strings.Join(ctxAdd, "\n\n") + "\n\n" + in.Text
		}
		s.Msgs = append(s.Msgs, chat2Msg{Who: "user", Text: in.Text, Ts: time.Now().Format(time.RFC3339), Atts: in.Atts})
		if s.Title == "محادثة جديدة" && in.Text != "" {
			t := []rune(in.Text)
			if len(t) > 40 {
				t = t[:40]
			}
			s.Title = string(t)
		}
		s.Ts = time.Now().Format(time.RFC3339)
		hint := in.Model
		if hint != "auto-light" && hint != "auto-strong" && hint != "auto-build" {
			hint = "auto"
		}
		msgs := []Msg{{"system", chat2System}}
		for _, m := range s.Msgs {
			role := "user"
			if m.Who == "assistant" {
				role = "assistant"
			}
			msgs = append(msgs, Msg{role, m.Text})
		}
		msgs[len(msgs)-1].Content = userText // attach file context to the live message only
		if sc := skillContext(in.Text); sc != "" {
			msgs = append(msgs, Msg{"system", sc})
		}
		if lib := g.skillsInject(in.Text, "chat2"); lib != "" { // library skills, matched and budgeted
			msgs = append(msgs, Msg{"system", lib})
		}
		if lc := libContext(in.Text, 3); lc != "" {
			msgs = append(msgs, Msg{"system", lc})
		}
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		txt, model, err := g.engine().llm(ctx, hint, "chat2", msgs)
		if err != nil {
			writeErr(w, 503, err.Error())
			return
		}
		s.Msgs = append(s.Msgs, chat2Msg{Who: "assistant", Text: txt, Ts: time.Now().Format(time.RFC3339)})
		if err := g.chat2Save(s); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]string{"reply": txt, "model": model, "title": s.Title})
	})
}

func isTextFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".go", ".py", ".js", ".ts", ".json", ".yaml", ".yml", ".toml", ".html", ".css", ".sh", ".c", ".h", ".cpp", ".java", ".rs", ".sql", ".csv", ".log", ".xml", ".ini", ".cfg", ".env":
		return true
	}
	return false
}

const chat2System = `أنت مساعد Zaynox الذكي. بتتكلم بالعامية المصرية الواضحة، بتجاوب على أي سؤال، وبتساعد Mo في البرمجة والتعلم والحياة اليومية. لو السؤال تقني اشرح ببساطة وبالأمثلة. متقولش إنك موديل لغوي من شركة تانية؛ انت مساعد Zaynox.`
