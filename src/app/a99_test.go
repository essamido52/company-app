package app

// Order item 8: idle-time improvement. Every hard limit the owner set has a test.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func idleSetup(t *testing.T) (*Gateway, string) {
	t.Helper()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := g.projectPath("p1")
	os.MkdirAll(dir, 0o755)
	f := filepath.Join(dir, "main.py")
	os.WriteFile(f, []byte("print('a')\n"), 0o644)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(f, old, old)
	os.Chtimes(dir, old, old)
	return g, dir
}

func idleOn(t *testing.T, g *Gateway, budget int) {
	t.Helper()
	if err := writeJSON(g.idleCfgFile(), idleCfg{Enabled: true, Projects: []string{"p1"}, IdleMinutes: 5, DailyBudget: budget}); err != nil {
		t.Fatal(err)
	}
}

func idleFake(t *testing.T, out string, calls *int) {
	old := idleLLM
	idleLLM = func(ctx context.Context, g *Gateway, prompt string) (string, error) {
		*calls++
		if out == "ERR" {
			return "", errors.New("down")
		}
		return out, nil
	}
	t.Cleanup(func() { idleLLM = old })
}

func TestIdleIsOffByDefaultAndOnlyForNamedProjects(t *testing.T) {
	g, _ := idleSetup(t)
	if ok, _ := g.idleCanStart("p1", time.Now(), false); ok {
		t.Fatal("off by default")
	}
	idleOn(t, g, 2)
	if ok, why := g.idleCanStart("p1", time.Now(), false); !ok {
		t.Fatalf("an allowed quiet project may start: %s", why)
	}
	os.MkdirAll(g.projectPath("other"), 0o755)
	if ok, _ := g.idleCanStart("other", time.Now(), false); ok {
		t.Fatal("a project that is not on the list is never touched")
	}
}

func TestIdleWaitsWhileBusyOrNotQuiet(t *testing.T) {
	g, dir := idleSetup(t)
	idleOn(t, g, 2)
	// a plan item that is not accepted = something is still open
	g.Mem.DB.Exec(`INSERT INTO plan_items(project,num,phase,step,text,text_hash,status,updated) VALUES('p1',1,'م','','x','h','pending',?)`, now())
	if ok, _ := g.idleCanStart("p1", time.Now(), false); ok {
		t.Fatal("open plan items block it")
	}
	g.Mem.DB.Exec(`UPDATE plan_items SET status='accepted' WHERE project='p1'`)
	if ok, _ := g.idleCanStart("p1", time.Now(), false); !ok {
		t.Fatal("all accepted and quiet: allowed")
	}
	// a file touched a minute ago: not idle yet (the automatic path), but a manual ask passes that one rule
	os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('b')\n"), 0o644)
	if ok, _ := g.idleCanStart("p1", time.Now(), false); ok {
		t.Fatal("recent activity blocks the automatic start")
	}
	if ok, _ := g.idleCanStart("p1", time.Now(), true); !ok {
		t.Fatal("an explicit click skips only the quiet-time rule")
	}
}

func TestIdleProposalIsFilteredAndWritesNothing(t *testing.T) {
	g, dir := idleSetup(t)
	idleOn(t, g, 2)
	calls := 0
	idleFake(t, `نص قبل [
	 {"path":"main.py","content":"print('better')\n","reason":"أوضح"},
	 {"path":"../evil.py","content":"x","reason":"x"},
	 {"path":".git/config","content":"x","reason":"x"},
	 {"path":"app.env","content":"K=1","reason":"x"},
	 {"path":"secret_notes.txt","content":"x","reason":"x"},
	 {"path":"new.md","content":"# hi\n","reason":"توثيق"}
	] نص بعد`, &calls)
	b, err := g.idleGenerate(context.Background(), "p1", time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || b.Status != "pending" || len(b.Changes) != 2 {
		t.Fatalf("one call, two safe changes, pending: calls=%d %+v", calls, b)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "main.py"))
	if string(got) != "print('a')\n" {
		t.Fatalf("a proposal changes no file: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "..", "evil.py")); err == nil {
		t.Fatal("nothing outside the project")
	}
	if !strings.Contains(b.Report, "مفيش ملف بيتمسح") || !strings.Contains(b.Report, "اتخطّيت") {
		t.Fatalf("the impact report says what it did and skipped: %s", b.Report)
	}
	if !strings.Contains(b.Changes[0].Diff, "+ print('better')") {
		t.Fatalf("the exact diff is shown: %s", b.Changes[0].Diff)
	}
	// while a batch waits, nothing new starts
	if ok, _ := g.idleCanStart("p1", time.Now(), true); ok {
		t.Fatal("an unreviewed batch blocks a new one")
	}
}

func TestIdleApplyExactlyWhatWasApprovedAndUndo(t *testing.T) {
	g, dir := idleSetup(t)
	idleOn(t, g, 2)
	calls := 0
	idleFake(t, `[{"path":"main.py","content":"print('better')\n","reason":"أوضح"},{"path":"new.md","content":"# hi\n","reason":"توثيق"}]`, &calls)
	b, _ := g.idleGenerate(context.Background(), "p1", time.Now(), false)
	// approve only main.py
	ab, err := g.idleApply(b.ID, []string{"main.py"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "main.py"))
	if string(got) != "print('better')\n" {
		t.Fatalf("the approved content is written byte for byte: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.md")); err == nil {
		t.Fatal("a file that was not approved is not written")
	}
	if len(ab.Applied) != 1 {
		t.Fatalf("applied: %v", ab.Applied)
	}
	orig, err := os.ReadFile(filepath.Join(dir, ".zaynox-backups", "idle-"+b.ID, "main.py"))
	if err != nil || string(orig) != "print('a')\n" {
		t.Fatalf("the original is copied first: %v %q", err, orig)
	}
	if _, err := g.idleApply(b.ID, nil); err == nil {
		t.Fatal("a closed batch cannot be applied twice")
	}
	if err := g.idleUndo(b.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(filepath.Join(dir, "main.py"))
	if string(got) != "print('a')\n" {
		t.Fatalf("undo puts the original back: %q", got)
	}
}

func TestIdleStaleBatchAppliesNothing(t *testing.T) {
	g, dir := idleSetup(t)
	idleOn(t, g, 2)
	calls := 0
	idleFake(t, `[{"path":"main.py","content":"print('better')\n","reason":"x"},{"path":"new.md","content":"# hi\n","reason":"y"}]`, &calls)
	b, _ := g.idleGenerate(context.Background(), "p1", time.Now(), false)
	os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('owner edited')\n"), 0o644)
	if _, err := g.idleApply(b.ID, nil); err == nil {
		t.Fatal("a file that changed after the proposal must stop the batch")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "main.py"))
	if string(got) != "print('owner edited')\n" {
		t.Fatalf("the owner's edit is untouched: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.md")); err == nil {
		t.Fatal("nothing from a stale batch is applied")
	}
	if g.idleLoadBatches()[0].Status != "stale" {
		t.Fatal("the batch is marked stale")
	}
}

func TestIdleDailyBudgetStopsItAndAFailingModelStillCounts(t *testing.T) {
	g, _ := idleSetup(t)
	idleOn(t, g, 2)
	calls := 0
	idleFake(t, "ERR", &calls)
	for i := 0; i < 2; i++ {
		if _, err := g.idleGenerate(context.Background(), "p1", time.Now(), true); err == nil {
			t.Fatal("the model is down")
		}
	}
	if calls != 2 {
		t.Fatalf("two attempts: %d", calls)
	}
	if _, err := g.idleGenerate(context.Background(), "p1", time.Now(), true); err == nil || calls != 2 {
		t.Fatalf("the budget is gone: no third request (calls=%d err=%v)", calls, err)
	}
	// the next day it has a fresh budget
	if g.idleBudgetLeft(time.Now().Add(26*time.Hour)) != 2 {
		t.Fatal("a new day, a new budget")
	}
}

func TestIdleTickDoesNothingWhenOffOrNotQuiet(t *testing.T) {
	g, dir := idleSetup(t)
	calls := 0
	idleFake(t, `[]`, &calls)
	g.idleTick(time.Now())
	if calls != 0 {
		t.Fatal("off: no call")
	}
	idleOn(t, g, 2)
	os.WriteFile(filepath.Join(dir, "main.py"), []byte("x\n"), 0o644) // just touched
	g.idleTick(time.Now())
	if calls != 0 {
		t.Fatal("not quiet: no call")
	}
}

func TestIdleRejectAndUI(t *testing.T) {
	g, _ := idleSetup(t)
	idleOn(t, g, 2)
	calls := 0
	idleFake(t, `[{"path":"new.md","content":"# hi\n","reason":"y"}]`, &calls)
	b, _ := g.idleGenerate(context.Background(), "p1", time.Now(), false)
	if err := g.idleReject(b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := g.idleApply(b.ID, nil); err == nil {
		t.Fatal("a rejected batch cannot be applied")
	}
	uiWant(t, uiIndex(t), "idleShow()", "/api/idle/approve", "/api/idle/config", "التحسين وقت الفراغ")
}
