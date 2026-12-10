package app

// The window needs a stable id per chat message so it can branch "up to this
// message". /api/chat/history now returns id next to who/text/ts, and that id is
// the same one /api/chat/branch accepts as up_to.

import (
	"fmt"
	"os"
	"testing"
)

func TestChatHistoryCarriesStableIDs(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	g.addChat("p1", "user", "أول رسالة")
	g.addChat("p1", "company", "أول رد")
	g.addChat("p1", "user", "تالت رسالة")

	rows := g.chatHistoryRows("p1")
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	seen := map[int64]bool{}
	prev := int64(0)
	for i, r := range rows {
		id, ok := r["id"].(int64)
		if !ok || id <= 0 {
			t.Fatalf("row %d has no usable id: %v", i, r)
		}
		if id <= prev {
			t.Fatalf("ids must be ascending: %v then %v", prev, id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %v", id)
		}
		seen[id] = true
		prev = id
		if r["text"] == nil || r["who"] == nil || r["ts"] == nil {
			t.Fatalf("old keys must stay: %v", r)
		}
	}

	// the id from history is the same message branch accepts as up_to
	stored := g.chatMsgRows("p1")
	if stored[1].ID != rows[1]["id"].(int64) {
		t.Fatalf("history id %v is not the stored row id %v", rows[1]["id"], stored[1].ID)
	}
	body := fmt.Sprintf(`{"from":"p1","up_to":%d,"to":"branch1"}`, rows[1]["id"].(int64))
	code, out := a63Call(t, g, (*Gateway).registerChatBranch, "POST", "/api/chat/branch", body)
	if code != 200 {
		t.Fatalf("branch with a history id must work: %d %v", code, out)
	}
	// رسالتين منقولين + سطر النظام اللي بيقول الفرع جاي منين
	got := g.chatMsgRows("branch1")
	if len(got) != 3 || got[1].Text != "أول رد" {
		t.Fatalf("branch must stop at that message: %+v", got)
	}
}
