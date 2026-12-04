package app

// A18 (group 1 #14, group 5 #3 in the build order): "try again with a
// clarification". A failed or rejected plan item goes back to pending with the
// owner's note appended, so the next run carries the clarification instead of
// starting from nothing. Pending and accepted items are refused: accepted
// stays accepted, pending does not need a retry.

import (
	"net/http"
	"strings"
)

func (g *Gateway) registerPlanRetry(mux *http.ServeMux) {
	g.regAPI(mux, "/api/plan/retry", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project string `json:"project"`
			Num     int    `json:"num"`
			Note    string `json:"note"`
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		note := strings.TrimSpace(in.Note)
		if note == "" {
			writeErr(w, 400, "اكتب التوضيح الأول")
			return
		}
		if len(note) > 1000 {
			note = note[:1000]
		}
		if g.Mem == nil {
			writeErr(w, 500, "المخزن مش متاح")
			return
		}
		var status, text string
		err := g.Mem.DB.QueryRow(`SELECT status, text FROM plan_items WHERE project=? AND num=?`, in.Project, in.Num).Scan(&status, &text)
		if err != nil {
			writeErr(w, 404, "مفيش نقطة بالرقم ده في الخطة")
			return
		}
		if status == "accepted" {
			writeErr(w, 409, "النقطة دي اتقبلت خلاص. لو عايز تغيّر فيها اعمل نقطة جديدة.")
			return
		}
		if status != "failed" && status != "rejected" {
			writeErr(w, 409, "النقطة دي لسه شغالة أو مستنية، مش محتاجة إعادة.")
			return
		}
		newText := text + "\n\nتوضيح من المالك: " + note
		if _, err := g.Mem.DB.Exec(`UPDATE plan_items SET text=?, text_hash=?, status='pending', gates_passed='', updated=? WHERE project=? AND num=?`,
			newText, sha([]byte(newText)), now(), in.Project, in.Num); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.Mem.DB.Exec(`INSERT INTO events(project,ts,kind,role,model,item,text) VALUES(?,?,?,?,?,?,?)`,
			in.Project, now(), "retry", "user", "", in.Num, "إعادة بتوضيح: "+note)
		g.logDecision("plan", "إعادة النقطة "+itoa(in.Num)+" في "+in.Project+" بتوضيح من المالك", "طلب المستخدم من الشاشة")
		jsonOut(w, map[string]any{"ok": "النقطة رجعت مستنية بالتوضيح. شغّل المشروع وهيتحاول تاني.", "num": in.Num})
	})
}
