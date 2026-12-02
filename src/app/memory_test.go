package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testMem(t *testing.T) (*Memory, string) {
	t.Helper()
	root := t.TempDir()
	m, err := OpenMemory(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m, root
}

const plan = `# المرحلة 1
### الخطوة أ
- زرار التسجيل: العرض 120 والارتفاع 40
- زرار الدخول
### الخطوة ب
1. صفحة الأخطاء
2) صفحة الإعدادات
٣. صفحة المساعدة
`

func TestLedgerNumbersAndFullText(t *testing.T) {
	m, _ := testMem(t)
	a, _, _, err := m.ImportPlan("p", plan)
	if err != nil || a != 5 {
		t.Fatalf("added %d err %v", a, err)
	}
	items, _ := m.Ledger("p")
	if len(items) != 5 || items[0].Text != "زرار التسجيل: العرض 120 والارتفاع 40" || items[0].Phase != "المرحلة 1" || items[2].Step != "الخطوة ب" || items[4].Num != 5 {
		t.Fatalf("bad items %+v", items)
	}
}

func TestAcceptNeedsRealGatesAndSkipDetection(t *testing.T) {
	m, _ := testMem(t)
	m.ImportPlan("p", plan)
	if err := m.Accept("p", 1, nil, 20); err == nil {
		t.Fatal("accepted with no gates")
	}
	if err := m.Accept("p", 1, []string{"build", "lint"}, 20); err == nil {
		t.Fatal("accepted with 2 of 20 gates")
	}
	if err := m.SetStatus("p", 1, "accepted"); err == nil {
		t.Fatal("SetStatus must not accept")
	}
	var g []string
	for i := 0; i < 20; i++ {
		g = append(g, "gate"+string(rune('a'+i)))
	}
	if err := m.Accept("p", 1, g, 20); err != nil {
		t.Fatal(err)
	}
	// the model jumps to item 4 while 2 and 3 are still pending
	m.SetStatus("p", 4, "implemented")
	sk, _ := m.Skipped("p")
	if len(sk) != 2 || sk[0].Num != 2 || sk[1].Num != 3 {
		t.Fatalf("skipped %+v", sk)
	}
	nx, _ := m.NextItems("p", 1)
	if nx[0].Num != 2 {
		t.Fatalf("next %+v", nx)
	}
	a, tot, _ := m.Progress("p")
	if a != 1 || tot != 5 {
		t.Fatalf("progress %d/%d", a, tot)
	}
}

func TestReimportKeepsUnchangedResetsChanged(t *testing.T) {
	m, _ := testMem(t)
	m.ImportPlan("p", plan)
	m.Accept("p", 1, []string{"g"}, 1)
	m.Accept("p", 2, []string{"g"}, 1)
	changedPlan := strings.Replace(plan, "زرار الدخول", "زرار الدخول بلون أزرق", 1)
	_, kept, changed, err := m.ImportPlan("p", changedPlan)
	if err != nil || kept != 4 || changed != 1 {
		t.Fatalf("kept %d changed %d err %v", kept, changed, err)
	}
	it, _ := m.Ledger("p")
	if it[0].Status != "accepted" || it[1].Status != "pending" {
		t.Fatalf("statuses %s %s", it[0].Status, it[1].Status)
	}
}

func TestCheckpointResume(t *testing.T) {
	m, root := testMem(t)
	m.SaveCheckpoint("p", 3, "قبل قطع النت", `{"step":"x"}`)
	m.SaveCheckpoint("p", 4, "بعد", `{"step":"y"}`)
	m.Close()
	m2, _ := OpenMemory(root) // simulate restart
	defer m2.Close()
	c, _ := m2.LatestCheckpoint("p")
	if c == nil || c.Item != 4 || c.State != `{"step":"y"}` {
		t.Fatalf("%+v", c)
	}
}

func writeProj(t *testing.T) string {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "node_modules/x"), 0o755)
	os.WriteFile(filepath.Join(dir, "node_modules/x/a.js"), []byte("function ignored(){}"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("import os\n\ndef one():\n    return 1\n\nclass Two:\n    def m(self):\n        return 2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("package x\n\nfunc A() int {\n\treturn 1\n}\n\nfunc (s *S) B() int {\n\treturn 2\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.ts"), []byte("export const f = (a) => {\n  return a\n}\nexport async function g() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{1, 0, 2}, 0o644)
	return dir
}

func TestIndexAndExactChunks(t *testing.T) {
	m, _ := testMem(t)
	dir := writeProj(t)
	n, err := m.IndexProject("p", dir)
	if err != nil || n != 3 { // a.py b.go c.ts (node_modules and binary skipped)
		t.Fatalf("files %d err %v", n, err)
	}
	s, _ := m.Symbols("p", "b.go")
	if len(s) != 2 || s[0].Name != "A" || s[1].Name != "B" {
		t.Fatalf("%+v", s)
	}
	ch, err := m.GetChunk("p", dir, "b.go", "B")
	if err != nil || !strings.Contains(ch, "func (s *S) B() int") || !strings.Contains(ch, "return 2") || strings.Contains(ch, "func A") {
		t.Fatalf("chunk %q %v", ch, err)
	}
	py, _ := m.GetChunk("p", dir, "a.py", "one")
	if !strings.Contains(py, "return 1") || strings.Contains(py, "class Two") {
		t.Fatalf("py chunk %q", py)
	}
	if _, err := m.GetChunk("p", dir, "../../etc/passwd", "x"); err == nil {
		t.Fatal("path escape allowed")
	}
}

func TestReadOnceUntilChanged(t *testing.T) {
	m, _ := testMem(t)
	dir := writeProj(t)
	if need, _ := m.NeedsRead("p", dir, "b.go"); !need {
		t.Fatal("first read must be needed")
	}
	m.MarkRead("p", dir, "b.go")
	if need, _ := m.NeedsRead("p", dir, "b.go"); need {
		t.Fatal("unchanged file asked again")
	}
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("package x\n// changed\n"), 0o644)
	if need, _ := m.NeedsRead("p", dir, "b.go"); !need {
		t.Fatal("changed file not detected")
	}
}

func TestBackupAndRestore(t *testing.T) {
	m, _ := testMem(t)
	dir := writeProj(t)
	orig, _ := os.ReadFile(filepath.Join(dir, "a.py"))
	stamp, err := m.BackupBeforeWrite("p", dir, "a.py")
	if err != nil || stamp == "" {
		t.Fatalf("%v", err)
	}
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("broken"), 0o644)
	if err := m.RestoreBackup("p", dir, "a.py", stamp); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(filepath.Join(dir, "a.py"))
	if string(now) != string(orig) {
		t.Fatal("not restored")
	}
	if s, _ := m.BackupBeforeWrite("p", dir, "new.txt"); s != "" {
		t.Fatal("backup of a file that does not exist")
	}
	if err := m.RestoreBackup("p", dir, "a.py", "../x"); err == nil {
		t.Fatal("bad stamp accepted")
	}
}

func TestGitCommitLogRestore(t *testing.T) {
	if !gitAvailable() {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if err := GitInit(dir); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "x.txt")
	os.WriteFile(f, []byte("v1"), 0o644)
	h1, err := GitCommit(dir, "step 1")
	if err != nil || h1 == "" {
		t.Fatalf("%v", err)
	}
	if h, _ := GitCommit(dir, "nothing"); h != "" {
		t.Fatal("empty commit")
	}
	os.WriteFile(f, []byte("v2"), 0o644)
	GitCommit(dir, "step 2")
	if err := GitRestore(dir, h1); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	if string(b) != "v1" {
		t.Fatalf("restore gave %s", b)
	}
	lg, _ := GitLog(dir, 10)
	if len(lg) != 3 {
		t.Fatalf("log %v", lg)
	}
	if err := GitRestore(dir, "--evil"); err == nil {
		t.Fatal("bad rev accepted")
	}
}

func TestLessonsInjectOnlyRelevant(t *testing.T) {
	m, _ := testMem(t)
	m.AddLesson(Lesson{Category: "sql", Cause: "الموديل بنى الاستعلام بدمج نص المستخدم في SQL", Signature: "sql-injection", Fix: "استخدم parameters", Rule: "ممنوع دمج مدخلات في استعلام SQL"})
	m.AddLesson(Lesson{Category: "ui", Cause: "الزرار من غير حالة disabled", Signature: "button-disabled", Fix: "ضيف disabled", Rule: "كل زرار له حالة disabled"})
	got, _ := m.RelevantLessons("اكتب استعلام SQL يجيب المستخدمين بالاسم", 3)
	if len(got) != 1 || got[0].Signature != "sql-injection" {
		t.Fatalf("%+v", got)
	}
	none, _ := m.RelevantLessons("اعمل قرص مضغوط", 3)
	if len(none) != 0 {
		t.Fatalf("unrelated lesson injected: %+v", none)
	}
	id1, _ := m.AddLesson(Lesson{Cause: "x2", Signature: "sql-injection", Fix: "تحديث"})
	all, _ := m.RelevantLessons("SQL", 5)
	if len(all) != 1 || all[0].Fix != "تحديث" || id1 != all[0].ID {
		t.Fatalf("signature not deduped: %+v", all)
	}
}
