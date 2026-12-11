package app

// Section 8 gaps (coverage map): guess the provider from the shape of a key (#105) and open
// the project folder in the file manager (#113). "Retry with a clarification" (#152) is page
// code only and reuses /api/chat/edit.

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// keyShapes: prefixes the providers document for their own keys. A match is a GUESS, shown as one:
// it never picks the provider by itself and the key is never stored or echoed here.
var keyShapes = []struct{ prefix, provider, name string }{
	{"sk-or-v1-", "openrouter", "OpenRouter"},
	{"gsk_", "groq", "Groq"},
	{"nvapi-", "nvidia", "NVIDIA NIM"},
	{"AIza", "google", "Google AI Studio (Gemini)"},
	{"csk-", "cerebras", "Cerebras"},
	{"hf_", "huggingface", "Hugging Face"},
}

// guessProviderFromKey returns the provider id and name, or "" when the shape says nothing.
// Mistral and Cloudflare keys have no documented prefix, so they are never guessed.
func guessProviderFromKey(key string) (id, name string) {
	k := strings.TrimSpace(key)
	for _, s := range keyShapes {
		if strings.HasPrefix(k, s.prefix) && len(k) >= len(s.prefix)+8 {
			return s.provider, s.name
		}
	}
	return "", ""
}

// openFolderFn is replaced in tests.
var openFolderFn = func(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = hiddenCommand("explorer", dir)
	case "darwin":
		cmd = hiddenCommand("open", dir)
	default:
		p, err := lookPathFn("xdg-open")
		if err != nil {
			return err
		}
		cmd = hiddenCommand(p, dir)
	}
	hideWindow(cmd)
	return cmd.Start()
}

func (g *Gateway) registerSection8(mux *http.ServeMux) {
	g.regAPI(mux, "/api/account/guess-provider", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key string `json:"key"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		id, name := guessProviderFromKey(in.Key)
		out := map[string]any{"ok": true, "guess": id != "", "provider": id, "name": name}
		if id != "" {
			out["note"] = "تخمين من شكل المفتاح بس، مش تأكيد. اتأكد من القايمة قبل ما تحفظ."
		}
		jsonOut(w, out)
	})
	g.regAPI(mux, "/api/project/open-folder", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
		}
		if r.Method == "POST" && !g.ownerActionOK(r) {
			writeErr(w, 403, "التأكيد لازم ييجي من واجهة البرنامج نفسها")
			return
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		dir := g.projectPath(in.Project)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			writeErr(w, 404, "مفيش مشروع بالاسم "+in.Project)
			return
		}
		if err := openFolderFn(dir); err != nil {
			writeErr(w, 501, "مش قادر أفتح الفولدر من هنا: "+redact(err.Error())+". المسار: "+dir)
			return
		}
		jsonOut(w, map[string]any{"ok": true, "path": dir})
	})
}
