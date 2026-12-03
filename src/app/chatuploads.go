package app

// C15: chat attachments (text and images) are saved under data/uploads and get a
// small text index, so the model can find them again by a word from the file.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type scUploadRecord struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Bytes   int64  `json:"bytes"`
	Preview string `json:"preview,omitempty"`
	At      string `json:"at"`
}

func scUploadsDir(g *Gateway) string { return filepath.Join(g.P.Data(), "uploads") }

func scUploadIndex(g *Gateway) string { return filepath.Join(scUploadsDir(g), "index.jsonl") }

// scSafeUploadName keeps only a simple base name.
func scSafeUploadName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	name = strings.TrimLeft(name, ".")
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '_' || r == ' ':
			b.WriteRune(r)
		case r > 127:
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = "attachment.txt"
	}
	if len([]rune(out)) > 80 {
		out = string([]rune(out)[:80])
	}
	return out
}

// scUploadKind says whether the file is an image or text by extension.
func scUploadKind(name, mime string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return "image"
	}
	if strings.HasPrefix(mime, "image/") {
		return "image"
	}
	return "text"
}

// scTextPreview turns file content into a short searchable preview.
func scTextPreview(s string, max int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		return string(r[:max]) + "..."
	}
	return string(r)
}

func (g *Gateway) scAppendUploadIndex(rec scUploadRecord) error {
	b, _ := json.Marshal(rec)
	f, err := os.OpenFile(scUploadIndex(g), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func (g *Gateway) scUploadRecords() []scUploadRecord {
	b, err := os.ReadFile(scUploadIndex(g))
	if err != nil {
		return nil
	}
	var out []scUploadRecord
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var r scUploadRecord
		if json.Unmarshal([]byte(ln), &r) == nil {
			out = append(out, r)
		}
	}
	return out
}

func (g *Gateway) handleUploads(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		proj := r.URL.Query().Get("project")
		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		if proj != "" && !scValidProject(proj) {
			writeErr(w, 400, "اسم المشروع غير سليم")
			return
		}
		var out []scUploadRecord
		for _, rec := range g.scUploadRecords() {
			if proj != "" && rec.Project != proj {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(rec.Name+" "+rec.Preview), q) {
				continue
			}
			out = append(out, rec)
		}
		res := map[string]any{"count": len(out), "uploads": out}
		if len(out) == 0 {
			res["hint"] = "مفيش مرفقات محفوظة بالشروط دي. ابعت ملف من المحادثة وهيتحفظ في data/uploads."
		}
		jsonOut(w, res)
		return
	}
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	var in struct {
		Project       string `json:"project"`
		Name          string `json:"name"`
		Text          string `json:"text"`
		ContentBase64 string `json:"content_base64"`
		Mime          string `json:"mime"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !scValidProject(in.Project) {
		writeErr(w, 400, "اسم المشروع غير سليم")
		return
	}
	name := scSafeUploadName(in.Name)
	var data []byte
	if in.ContentBase64 != "" {
		b, err := base64.StdEncoding.DecodeString(in.ContentBase64)
		if err != nil {
			writeErr(w, 400, "المحتوى مش base64 سليم")
			return
		}
		data = b
	} else {
		data = []byte(in.Text)
	}
	if len(data) == 0 {
		writeErr(w, 400, "المرفق فاضي")
		return
	}
	if len(data) > 5<<20 {
		writeErr(w, 400, "المرفق أكبر من 5 ميجا، صغّره الأول")
		return
	}
	dir := filepath.Join(scUploadsDir(g), in.Project)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 400, "مقدرتش أعمل فولدر المرفقات")
		return
	}
	stamp := g.now().Format("20060102-150405")
	path := filepath.Join(dir, stamp+"-"+name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		writeErr(w, 400, "مقدرتش أحفظ المرفق")
		return
	}
	kind := scUploadKind(name, in.Mime)
	rec := scUploadRecord{
		ID:      stamp + "-" + name,
		Project: in.Project,
		Name:    name,
		Path:    path,
		Kind:    kind,
		Bytes:   int64(len(data)),
		At:      time.Now().Format(time.RFC3339),
	}
	if kind == "text" {
		rec.Preview = scTextPreview(string(data), 400)
	}
	if err := g.scAppendUploadIndex(rec); err != nil {
		writeErr(w, 400, "الملف اتحفظ بس الفهرس مكتوبش")
		return
	}
	jsonOut(w, map[string]any{"ok": true, "upload": rec, "message": "المرفق اتحفظ واتفهرس: " + name})
}
