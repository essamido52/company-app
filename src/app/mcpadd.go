package app

// Adding an MCP server from the interface. The owner does not edit config files
// by hand, so the dashboard card writes the server into the app's own
// config/mcp.json and rescans, instead of asking him to type JSON.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// mcpAddNameRe keeps the name usable in a prompt and in a tool reference
// ("Server/tool"), so no slashes, quotes or newlines.
var mcpAddNameRe = regexp.MustCompile(`^[^\s/\\"'<>]{1,40}$`)

// mcpArgsFrom accepts the args field as a list or as one typed line.
func mcpArgsFrom(v any) []string {
	switch t := v.(type) {
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		return mcpSplitArgs(t)
	}
	return nil
}

// mcpSplitArgs splits the args line the owner types, honouring quotes so a path
// or a value with a space stays one argument.
func mcpSplitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// mcpOwnConfig is the app's own config file: the one the interface writes.
func (g *Gateway) mcpOwnConfig() string { return filepath.Join(g.P.Config(), "mcp.json") }

func (g *Gateway) mcpOwnRead() map[string]any {
	var doc map[string]any
	if b, err := os.ReadFile(g.mcpOwnConfig()); err == nil {
		json.Unmarshal(b, &doc)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	if _, ok := doc["mcpServers"].(map[string]any); !ok {
		doc["mcpServers"] = map[string]any{}
	}
	return doc
}

func (g *Gateway) mcpOwnWrite(doc map[string]any) error {
	if err := os.MkdirAll(g.P.Config(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(g.mcpOwnConfig(), append(b, '\n'), 0o644)
}

// mcpServerAfterRefresh finds one server in the freshly scanned list.
func (g *Gateway) mcpServerAfterRefresh(name string) mcpServer {
	st := g.mcp
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, s := range st.Servers {
		if s.Name == name {
			return s
		}
	}
	return mcpServer{}
}

func (g *Gateway) registerMCPAdd(mux *http.ServeMux) {
	// POST /api/mcp/add {name, command, args} -> writes config/mcp.json and rescans
	mux.HandleFunc("/api/mcp/add", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		if !g.ownerActionOK(r) {
			// starting a program on this machine needs an action in the app itself,
			// not a request from anything that can reach the port
			writeErr(w, 403, "التأكيد لازم ييجي من واجهة البرنامج نفسها")
			return
		}
		var in struct {
			Name    string `json:"name"`
			Command string `json:"command"`
			Args    any    `json:"args"`
			Confirm bool   `json:"confirm"` // the owner pressed the button: run it
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		cmd := strings.TrimSpace(in.Command)
		if !mcpAddNameRe.MatchString(name) {
			jsonOut(w, map[string]any{"ok": false, "hint": "اسم السيرفر لازم يبقى كلمة واحدة من غير مسافات ولا رموز (لحد 40 حرف)."})
			return
		}
		if cmd == "" {
			jsonOut(w, map[string]any{"ok": false, "hint": "اكتب الأمر اللي بيشغّل السيرفر (مثال: npx أو python أو مسار برنامج)."})
			return
		}
		doc := g.mcpOwnRead()
		servers := doc["mcpServers"].(map[string]any)
		entry := map[string]any{"command": cmd}
		if args := mcpArgsFrom(in.Args); len(args) > 0 {
			entry["args"] = args
		}
		servers[name] = entry
		if err := g.mcpOwnWrite(doc); err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ ملف الإعدادات: " + err.Error()})
			return
		}
		if !in.Confirm {
			// Saved, but nothing runs until the owner says so. Adding a server is a
			// decision, not a side effect of filling a form.
			jsonOut(w, map[string]any{"ok": true, "saved": true, "enabled": false, "name": name,
				"hint": "اتحفظ السيرفر " + name + " بس لسه مش شغال. اضغط تأكيد التشغيل عشان نبدأه ونقرا أدواته."})
			return
		}
		if err := g.mcpRecordConsent(name, cmd, mcpArgsFrom(in.Args), true); err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ قرار التشغيل: " + err.Error()})
			return
		}
		g.mcpRefresh()
		srv := g.mcpServerAfterRefresh(name)
		if srv.Error != "" {
			jsonOut(w, map[string]any{"ok": true, "saved": true, "name": name,
				"tools": []mcpTool{}, "warning": "اتحفظ، بس السيرفر مردّش: " + srv.Error})
			return
		}
		jsonOut(w, map[string]any{"ok": true, "saved": true, "name": name, "tools": srv.Tools,
			"summary": "اتحفظ السيرفر " + name + " وظهر " + itoa(len(srv.Tools)) + " أداة."})
	})

	// POST /api/mcp/enable {name, enabled} -> the owner's decision to run a server
	// or stop it. This is the only way a discovered server ever starts.
	mux.HandleFunc("/api/mcp/enable", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		if !g.ownerActionOK(r) {
			// starting a program on this machine needs an action in the app itself,
			// not a request from anything that can reach the port
			writeErr(w, 403, "التأكيد لازم ييجي من واجهة البرنامج نفسها")
			return
		}
		var in struct {
			Name    string `json:"name"`
			Enabled bool   `json:"enabled"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		if !mcpAddNameRe.MatchString(name) {
			jsonOut(w, map[string]any{"ok": false, "hint": "اسم السيرفر مش صالح."})
			return
		}
		if !in.Enabled {
			if err := g.mcpRevokeName(name); err != nil {
				jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ القرار: " + err.Error()})
				return
			}
			g.mcpRefresh()
			jsonOut(w, map[string]any{"ok": true, "enabled": false, "name": name, "summary": "اتوقف السيرفر " + name + "."})
			return
		}
		// the consent is bound to the exact command that will run
		def, ok := g.mcpDefOf(name)
		if !ok {
			jsonOut(w, map[string]any{"ok": false, "hint": "مش لاقي السيرفر " + name + " في الإعدادات المفحوصة. ضيفه الأول."})
			return
		}
		if err := g.mcpRecordConsent(name, def.Command, def.Args, true); err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ القرار: " + err.Error()})
			return
		}
		if in.Enabled {
			g.mcpRefresh()
			srv := g.mcpServerAfterRefresh(name)
			jsonOut(w, map[string]any{"ok": true, "enabled": true, "name": name, "tools": srv.Tools,
				"summary": "اتشغّل السيرفر " + name + " وظهر " + itoa(len(srv.Tools)) + " أداة."})
			return
		}
		g.mcpRefresh()
		jsonOut(w, map[string]any{"ok": true, "enabled": false, "name": name, "summary": "اتوقف السيرفر " + name + "."})
	})

	// POST /api/mcp/delete {name} -> removes it from the app's own config and rescans
	mux.HandleFunc("/api/mcp/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		if !g.ownerActionOK(r) {
			// starting a program on this machine needs an action in the app itself,
			// not a request from anything that can reach the port
			writeErr(w, 403, "التأكيد لازم ييجي من واجهة البرنامج نفسها")
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		doc := g.mcpOwnRead()
		servers := doc["mcpServers"].(map[string]any)
		if _, ok := servers[name]; !ok {
			jsonOut(w, map[string]any{"ok": false, "hint": "السيرفر " + name + " مش متسجل في إعدادات البرنامج. لو جاي من أداة تانية (Claude أو Cursor) امسحه من إعدادات الأداة دي."})
			return
		}
		delete(servers, name)
		if err := g.mcpOwnWrite(doc); err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": "مقدرناش نحفظ ملف الإعدادات: " + err.Error()})
			return
		}
		g.mcpForgetKnown(name)
		g.mcpRevokeName(name)
		g.mcpRefresh()
		jsonOut(w, map[string]any{"ok": true, "removed": name, "summary": "اتمسح السيرفر " + name + "."})
	})
}

// mcpForgetKnown drops a removed server from the known cache, otherwise the
// additive merge would keep listing it forever.
func (g *Gateway) mcpForgetKnown(name string) {
	known := map[string]mcpServer{}
	readJSON(g.mcpKnownPath(), &known)
	if _, ok := known[name]; !ok {
		return
	}
	delete(known, name)
	if b, err := json.MarshalIndent(known, "", "  "); err == nil {
		os.WriteFile(g.mcpKnownPath(), b, 0o644)
	}
}
