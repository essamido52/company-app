package app

// A18 (group 2 #24): edit one of your own messages in the project chat
// (chat_msgs, the screen's chat) and resend it. The conversation is
// snapshotted to data/chat-undo/ before anything is cut, so nothing is lost:
// the cut replies stay on disk with their timestamp.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type chatMsgRow struct {
	ID   int64  `json:"id"`
	Who  string `json:"who"`
	Text string `json:"text"`
	Ts   string `json:"ts"`
}

func (g *Gateway) chatMsgRows(project string) []chatMsgRow {
	rows, err := g.Mem.DB.Query(`SELECT id,who,text,ts FROM chat_msgs WHERE project=? ORDER BY id`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []chatMsgRow
	for rows.Next() {
		var m chatMsgRow
		if rows.Scan(&m.ID, &m.Who, &m.Text, &m.Ts) == nil {
			out = append(out, m)
		}
	}
	return out
}

// chatSnapshot keeps the whole conversation before an edit cuts it. Returns the
// file name (inside data/chat-undo/) or "" when the write failed.
func (g *Gateway) chatSnapshot(project string, rows []chatMsgRow) string {
	dir := filepath.Join(g.P.Data(), "chat-undo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	b, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return ""
	}
	name := "chat-" + project + "-" + time.Now().Format("20060102-150405") + ".json"
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		return ""
	}
	return name
}

// chatEditUserMsg replaces the user message at index with text and cuts every
// message after it. It refuses company messages, empty text and bad indexes.
func (g *Gateway) chatEditUserMsg(project string, index int, text string) (string, error) {
	rows := g.chatMsgRows(project)
	if index < 0 || index >= len(rows) {
		return "", errors.New("رقم الرسالة مش موجود")
	}
	if rows[index].Who != "user" {
		return "", errors.New("تقدر تعدل رسائلك إنت بس")
	}
	if text == "" {
		return "", errors.New("النص الجديد فاضي")
	}
	snap := g.chatSnapshot(project, rows)
	if _, err := g.Mem.DB.Exec(`UPDATE chat_msgs SET text=?, ts=? WHERE id=?`, text, time.Now().Format(time.RFC3339), rows[index].ID); err != nil {
		return "", err
	}
	if _, err := g.Mem.DB.Exec(`DELETE FROM chat_msgs WHERE project=? AND id>?`, project, rows[index].ID); err != nil {
		return "", err
	}
	return snap, nil
}

func (g *Gateway) registerChatEdit(mux *http.ServeMux) {
	g.regAPI(mux, "/api/chat/edit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
			Index   int    `json:"index"`
			Text    string `json:"text"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		snap, err := g.chatEditUserMsg(in.Project, in.Index, in.Text)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		msg := "اتعدلت. ابعتها تاني من خانة الإدخال."
		if snap != "" {
			msg = "اتعدلت، واللي اتقص محفوظ في " + snap + ". ابعتها تاني من خانة الإدخال."
		}
		jsonOut(w, map[string]any{"ok": true, "resend": in.Text, "snapshot": snap, "message": msg})
	})
}
