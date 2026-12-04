package app

// A18 (group 1 #3, group 5 #2 in the build order): branch a chat from any
// message. A new project is created with the conversation copied up to (and
// including) that message, so the owner can take a different direction without
// losing the original. Nothing is deleted: the source chat stays untouched.

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

func (g *Gateway) registerChatBranch(mux *http.ServeMux) {
	g.regAPI(mux, "/api/chat/branch", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			From string `json:"from"`
			UpTo int64  `json:"up_to"` // copy messages 1..up_to (by row id order)
			To   string `json:"to"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.From) || !g.okProject(w, in.To) {
			return
		}
		if in.From == in.To {
			writeErr(w, 400, "اكتب اسم مختلف عن الأصل")
			return
		}
		if in.UpTo <= 0 {
			writeErr(w, 400, "رقم الرسالة غير سليم")
			return
		}
		if _, err := os.Stat(g.projectPath(in.From)); err != nil {
			writeErr(w, 404, "مفيش مشروع بالاسم "+in.From)
			return
		}
		if _, err := os.Stat(g.projectPath(in.To)); err == nil {
			writeErr(w, 409, "في مشروع بالاسم "+in.To+" بالفعل")
			return
		}
		rows := g.chatMsgRows(in.From)
		var keep []chatMsgRow
		for _, m := range rows {
			if m.ID <= in.UpTo {
				keep = append(keep, m)
			}
		}
		if len(keep) == 0 {
			writeErr(w, 404, "مفيش رسالة بالرقم ده")
			return
		}
		if err := os.MkdirAll(g.projectPath(in.To), 0o755); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		for _, m := range keep {
			g.Mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text) VALUES(?,?,?,?)`, in.To, m.Ts, m.Who, m.Text)
		}
		g.addChat(in.To, "system", "النسخة دي اتفرعت من "+in.From+" لحد الرسالة رقم "+fmt.Sprint(in.UpTo)+" ("+time.Now().Format("2006-01-02 15:04")+")")
		g.logDecision("project", "اتفرعت محادثة "+in.From+" لحد رسالة "+fmt.Sprint(in.UpTo)+" باسم "+in.To, "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "اتفرعت المحادثة باسم " + in.To, "to": in.To, "copied": len(keep)})
	})
}
