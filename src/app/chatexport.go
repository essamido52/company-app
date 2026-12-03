package app

// C28: export one project chat as a markdown file. Markdown only, no PDF.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type scChatRow struct {
	Who  string `json:"who"`
	Text string `json:"text"`
	TS   string `json:"ts"`
}

// scChatMarkdown turns chat rows into markdown, keeping code blocks as they are.
func scChatMarkdown(project string, rows []scChatRow) string {
	var sb strings.Builder
	sb.WriteString("# محادثة المشروع: " + project + "\n\n")
	if len(rows) == 0 {
		sb.WriteString("_مفيش رسايل في المحادثة دي._\n")
		return sb.String()
	}
	for _, r := range rows {
		name := "الشركة"
		if r.Who == "user" || r.Who == "owner" {
			name = "أنا"
		}
		sb.WriteString("**" + name + "**")
		if r.TS != "" {
			sb.WriteString(" (" + r.TS + ")")
		}
		sb.WriteString(":\n\n" + strings.TrimSpace(r.Text) + "\n\n---\n\n")
	}
	return sb.String()
}

func (g *Gateway) handleChatExportMD(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "اختار مشروع في POST وهتلاقي ملف markdown فيه المحادثة كاملة."})
		return
	}
	var in struct {
		Project string `json:"project"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if _, err := scProjectDir(g, in.Project); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if g.Mem == nil {
		jsonOut(w, map[string]any{"ok": false, "hint": "الذاكرة مش مفتوحة، فمش قادر أقرا المحادثة."})
		return
	}
	rows, err := g.Mem.DB.Query(`SELECT who,text,ts FROM chat_msgs WHERE project=? ORDER BY id`, in.Project)
	if err != nil {
		jsonOut(w, map[string]any{"ok": false, "hint": "مقدرتش أقرا المحادثة من الذاكرة."})
		return
	}
	defer rows.Close()
	var list []scChatRow
	for rows.Next() {
		var row scChatRow
		if rows.Scan(&row.Who, &row.Text, &row.TS) == nil {
			list = append(list, row)
		}
	}
	md := scChatMarkdown(in.Project, list)
	outDir := filepath.Join(g.P.Data(), "exports")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		writeErr(w, 400, "مقدرتش أعمل فولدر التصدير")
		return
	}
	path := filepath.Join(outDir, "chat-"+in.Project+"-"+g.now().Format("20060102-150405")+".md")
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		writeErr(w, 400, "مقدرتش أكتب ملف التصدير")
		return
	}
	jsonOut(w, map[string]any{"ok": true, "path": path, "messages": len(list), "markdown": md,
		"message": "المحادثة اتصدرت markdown في " + path})
}
