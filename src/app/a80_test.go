package app

// A18 group 5 (items 1-5, 7, 9, 10): cross-project file search, branch a chat
// from any message, retry with clarification, instant translation, read aloud,
// webhook on finish, backup to a drive, quick idea box. UI wiring is verified
// by page-content greps (uiWant).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileSearchAcrossProjects(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	os.MkdirAll(g.projectPath("p2"), 0o755)
	os.WriteFile(filepath.Join(g.projectPath("p1"), "a.py"), []byte("print('قاهرة')\n"), 0o644)
	os.WriteFile(filepath.Join(g.projectPath("p2"), "b.py"), []byte("x=1\nprint('قاهرة')\n"), 0o644)
	os.MkdirAll(filepath.Join(g.projectPath("p2"), ".git"), 0o755)
	os.WriteFile(filepath.Join(g.projectPath("p2"), ".git", "cfg"), []byte("قاهرة\n"), 0o644)
	code, out := a63Call(t, g, (*Gateway).registerFileSearch, "GET", "/api/search/files?q="+`%D9%82%D8%A7%D9%87%D8%B1%D8%A9`, "")
	if code != 200 {
		t.Fatalf("file search must succeed: %d %v", code, out)
	}
	hits, _ := out["hits"].([]any)
	if len(hits) != 2 {
		t.Fatalf("one hit per project, never inside .git: %v", hits)
	}
	// an empty query gives no hits
	_, out = a63Call(t, g, (*Gateway).registerFileSearch, "GET", "/api/search/files?q=", "")
	if hits, _ := out["hits"].([]any); len(hits) != 0 {
		t.Fatalf("an empty query finds nothing: %v", hits)
	}
}

func TestChatBranchCopiesUpToTheMessage(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("src1"), 0o755)
	g.addChat("src1", "user", "أول رسالة")
	g.addChat("src1", "company", "أول رد")
	g.addChat("src1", "user", "تالت رسالة")
	rows := g.chatMsgRows("src1")
	if len(rows) != 3 {
		t.Fatalf("setup: %+v", rows)
	}
	body := fmt.Sprintf(`{"from":"src1","up_to":%d,"to":"branch1"}`, rows[1].ID)
	code, out := a63Call(t, g, (*Gateway).registerChatBranch, "POST", "/api/chat/branch", body)
	if code != 200 {
		t.Fatalf("branch must succeed: %d %v", code, out)
	}
	got := g.chatMsgRows("branch1")
	if len(g.chatMsgRows("src1")) != 3 {
		t.Fatal("the source chat stays untouched")
	}
	// copied 2 messages + the system note
	if len(got) != 3 || got[1].Text != "أول رد" {
		t.Fatalf("the branch keeps the messages up to the pick: %+v", got)
	}
	if !strings.Contains(got[2].Text, "اتفرعت") {
		t.Fatalf("the branch says where it came from: %+v", got)
	}
	code, _ = a63Call(t, g, (*Gateway).registerChatBranch, "POST", "/api/chat/branch", fmt.Sprintf(`{"from":"src1","up_to":%d,"to":"branch1"}`, rows[0].ID))
	if code != 409 {
		t.Fatalf("an existing target is a 409: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerChatBranch, "POST", "/api/chat/branch", `{"from":"ghost","up_to":1,"to":"b2"}`)
	if code != 404 {
		t.Fatalf("a missing source is a 404: %d", code)
	}
}

func TestPlanRetryWithClarification(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(g.projectPath("p1"), 0o755)
	ins := func(num int, status string) {
		if _, err := g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES(?,?,?,?,?,?,?,?)`,
			"p1", num, "م", "", "اعمل كده", sha([]byte("اعمل كده")), status, now()); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "failed")
	ins(2, "accepted")
	code, out := a63Call(t, g, (*Gateway).registerPlanRetry, "POST", "/api/plan/retry", `{"project":"p1","num":1,"note":"خليه async"}`)
	if code != 200 {
		t.Fatalf("retry must succeed: %d %v", code, out)
	}
	items, _ := g.Mem.Ledger("p1")
	if items[0].Status != "pending" || !strings.Contains(items[0].Text, "توضيح من المالك: خليه async") {
		t.Fatalf("the item goes back to pending with the note: %+v", items[0])
	}
	code, _ = a63Call(t, g, (*Gateway).registerPlanRetry, "POST", "/api/plan/retry", `{"project":"p1","num":2,"note":"x"}`)
	if code != 409 {
		t.Fatalf("an accepted item is never reopened: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerPlanRetry, "POST", "/api/plan/retry", `{"project":"p1","num":1,"note":""}`)
	if code != 400 {
		t.Fatalf("an empty note is a 400: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerPlanRetry, "POST", "/api/plan/retry", `{"project":"p1","num":99,"note":"x"}`)
	if code != 404 {
		t.Fatalf("a missing item is a 404: %d", code)
	}
}

func TestWebhookDoneSavesTheURL(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, out := a63Call(t, g, (*Gateway).registerWebhookDone, "POST", "/api/webhook/done", `{"url":"https://example.com/hook"}`)
	if code != 200 || out["ok"] != true {
		t.Fatalf("saving the url must succeed: %d %v", code, out)
	}
	_, out = a63Call(t, g, (*Gateway).registerWebhookDone, "GET", "/api/webhook/done", "")
	if out["url"] != "https://example.com/hook" {
		t.Fatalf("the url must round-trip: %v", out)
	}
	code, _ = a63Call(t, g, (*Gateway).registerWebhookDone, "POST", "/api/webhook/done", `{"url":"ftp://x"}`)
	if code != 400 {
		t.Fatalf("a non-http url is a 400: %d", code)
	}
}

func TestIdeasBoxRoundTrip(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, out := a63Call(t, g, (*Gateway).registerIdeas, "POST", "/api/ideas/add", `{"text":"اعمل تطبيق وصفات"}`)
	if code != 200 {
		t.Fatalf("add must succeed: %d %v", code, out)
	}
	ideas, _ := out["ideas"].([]any)
	if len(ideas) != 1 {
		t.Fatalf("the idea is saved: %v", out)
	}
	id, _ := ideas[0].(map[string]any)["id"].(string)
	code, _ = a63Call(t, g, (*Gateway).registerIdeas, "POST", "/api/ideas/delete", fmt.Sprintf(`{"id":%q}`, id))
	if code != 200 {
		t.Fatal(code)
	}
	_, out = a63Call(t, g, (*Gateway).registerIdeas, "GET", "/api/ideas", "")
	if ideas, _ := out["ideas"].([]any); len(ideas) != 0 {
		t.Fatalf("a deleted idea is gone: %v", ideas)
	}
}

func TestBackupDriveRefusesBadPaths(t *testing.T) {
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := a63Call(t, g, (*Gateway).registerBackupDrive, "POST", "/api/backup/drive", `{"path":""}`)
	if code != 400 {
		t.Fatalf("an empty path is a 400: %d", code)
	}
	code, _ = a63Call(t, g, (*Gateway).registerBackupDrive, "POST", "/api/backup/drive", `{"path":"/no/such/dir/xyz"}`)
	if code != 400 {
		t.Fatalf("a missing path is a 400: %d", code)
	}
	// a real folder works
	dest := t.TempDir()
	code, out := a63Call(t, g, (*Gateway).registerBackupDrive, "POST", "/api/backup/drive", fmt.Sprintf(`{"path":%q}`, dest))
	if code != 200 {
		t.Fatalf("a real folder works: %d %v", code, out)
	}
	if f, _ := out["file"].(string); f == "" {
		t.Fatalf("the backup file is named: %v", out)
	} else if _, err := os.Stat(f); err != nil {
		t.Fatalf("the backup file exists: %v", err)
	}
}

func TestA80ToA87UIWiring(t *testing.T) {
	s := uiIndex(t)
	uiWant(t, s,
		// 1 cross-project file search
		"fsFind()", "/api/search/files", "ابحث في ملفات كل المشاريع",
		// 2 branch a chat
		"branchMsg(", "/api/chat/branch", "فرّع المحادثة من هنا",
		// 3 retry with clarification
		"planRetry(", "/api/plan/retry", "جرّب تاني بتوضيح",
		// 4 instant translation
		"trMsg(", "/api/translate",
		// 5 read aloud
		"speakMsg(", "speechSynthesis",
		// 7 webhook on finish
		"whSet()", "/api/webhook/done", "webhook لما الشغل يخلص",
		// 9 backup to a drive
		"bkpGo()", "/api/backup/drive", "نسخة احتياطية على فلاشة",
		// 10 quick idea box
		"ideaAdd()", "/api/ideas", "صندوق الأفكار السريع",
	)
}
