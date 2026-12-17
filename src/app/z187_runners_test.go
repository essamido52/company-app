package app

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// z187: كل نوع مشروع بيتعرف عليه وبينتاخد له أوامر البناء والتست الصح.
func TestZ187EveryProjectKindPicksItsCommands(t *testing.T) {
	cases := []struct{ file, kind, cmd string }{
		{"go.mod", "Go", "go build ./..."},
		{"package.json", "Node", "npm test --silent"},
		{"pyproject.toml", "Python", "python3 -m pytest -q"},
		{"Cargo.toml", "Rust", "cargo test"},
		{"pom.xml", "Maven", "mvn -q test"},
		{"build.gradle", "Gradle", "gradle test"},
		{"x.csproj", ".NET", "dotnet test"},
		{"Gemfile", "Ruby", "bundle exec rspec"},
		{"composer.json", "PHP", "vendor/bin/phpunit"},
		{"mix.exs", "Elixir", "mix test"},
		{"pubspec.yaml", "Dart", "dart test"},
		{"Package.swift", "Swift", "swift test"},
		{"CMakeLists.txt", "CMake", "ctest --output-on-failure"},
		{"Makefile", "Make", "make test"},
		{"test.sh", "script", "sh test.sh"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := writeFileForTest(dir, c.file, "x\n"); err != nil {
			t.Fatal(err)
		}
		files := dirSourcesForTest(t, dir)
		r, ok := pickRunner(dir, files)
		if !ok || r.Kind != c.kind {
			t.Fatalf("%s: النوع %q، المفروض %q", c.file, r.Kind, c.kind)
		}
		labels := []string{}
		for _, s := range append(append([]projStep{}, r.Build...), r.Test...) {
			labels = append(labels, s.Label)
		}
		if !strings.Contains(strings.Join(labels, " | "), c.cmd) {
			t.Fatalf("%s: الأوامر %v مفيهاش %q", c.file, labels, c.cmd)
		}
	}
}

// z187: مشروع مش معروف = غير متحقق برسالة صريحة، مش ناجح ومش فاشل.
func TestZ187UnknownProjectIsUnverifiedNotPass(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "notes.txt", "مفيش مشروع هنا\n"); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Unverified {
		t.Fatalf("مشروع مش معروف ماتحسبش غير متحقق: %+v", g)
	}
	if g.Passed {
		t.Fatal("مشروع مش معروف اتحسب ناجح")
	}
	if !strings.Contains(g.Why, "مش عارف أختبر المشروع") {
		t.Fatalf("الرسالة مش واضحة: %q", g.Why)
	}
	if len(g.Findings) != 0 {
		t.Fatalf("اتحسب فشل: %+v", g.Findings)
	}
	if !noTestsOnly(g) {
		t.Fatal("غير المتحقق اتحسب فشل في قاعدة النقطة")
	}
}

// z190: الأداة الناقصة بتقول إنها مش موجودة، والفحص يبقى غير متحقق. التست ده مش
// بيعتمد على إن أداة معينة مش منصبة: بيستخدم اسم أداة مش موجود أصلًا.
func TestZ187MissingToolIsUnverifiedNotAFalseFailure(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "Cargo.toml", "[package]\nname=\"x\"\n"); err != nil {
		t.Fatal(err)
	}
	g := GateResult{ID: "tests", Name: "تشغيل الاختبارات الفعلية"}
	var notes []string
	runProjectSteps(&g, dir, []projStep{{Tool: "cargo-nope-xyz", Args: []string{"test"}, Label: "cargo-nope-xyz test", Timeout: time.Minute}}, &notes)
	if !g.Unverified || g.Passed || g.Applicable {
		t.Fatalf("أداة مش موجودة وكان المفروض يبقى غير متحقق: %+v", g)
	}
	if !strings.Contains(g.Why, "cargo-nope-xyz") || !strings.Contains(g.Why, "مش منصب") {
		t.Fatalf("مفيش سطر بيقول إن الأداة مش موجودة: %q", g.Why)
	}
	if len(g.Findings) != 0 {
		t.Fatalf("اتحسب فشل: %+v", g.Findings)
	}
	// ونفس الحكم لو الأداة رجعت ١٢٧ أو نص «command not found»
	if !isMissingToolErr("sh: 1: cargo-nope-xyz: command not found", errors.New("exit status 127")) {
		t.Fatal("كود الخروج ١٢٧ ونص command not found ماتحسبوش أداة ناقصة")
	}
	if !isMissingToolErr("'cargo-nope-xyz' is not recognized as an internal or external command", errors.New("exit status 1")) {
		t.Fatal("رسالة ويندوز ماتحسبتش أداة ناقصة")
	}
	if isMissingToolErr("no targets specified in the manifest", errors.New("exit status 101")) {
		t.Fatal("فشل حقيقي في المشروع اتحسب أداة ناقصة")
	}
}

// z187: test.sh بيتشغل فعلًا، والنتيجة بتتسجل بالأمر وكود الخروج.
func TestZ187ShellTestScriptRunsForReal(t *testing.T) {
	// z247: السكربت ده بيتشغل بـsh. على ويندوز sh مش مضمون (بيجي مع Git Bash بس)،
	// فالتست بيتخطى بكلام واضح بدل ما يفشل على منصة مفيهاش الأداة.
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("ENV-SKIP: sh مش موجود على " + runtime.GOOS + " — الفحص ده بيتحقق على المنصات اللي فيها sh")
	}
	dir := t.TempDir()
	if err := writeFileForTest(dir, "test.sh", "#!/bin/sh\necho running-my-tests\nexit 0\n"); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable || !g.Passed {
		t.Fatalf("test.sh ماعدّاش: %+v", g)
	}
	if !strings.Contains(g.Note, "sh test.sh") || !strings.Contains(g.Note, "exit 0") {
		t.Fatalf("الأمر وكود الخروج مش متسجلين: %q", g.Note)
	}
	t.Logf("REAL NOTE:\n%s", g.Note)

	bad := t.TempDir()
	if err := writeFileForTest(bad, "test.sh", "#!/bin/sh\necho it-broke\nexit 3\n"); err != nil {
		t.Fatal(err)
	}
	gb := gateTests(bad, dirSourcesForTest(t, bad))
	if gb.Passed {
		t.Fatalf("سكربت فاشل عدّى: %+v", gb)
	}
	if !strings.Contains(gb.Findings[0].Msg, "exit status 3") || !strings.Contains(gb.Findings[0].Msg, "it-broke") {
		t.Fatalf("سبب الفشل ناقص: %s", gb.Findings[0].Msg)
	}
}

// z187: Makefile فيه target اسمه test بيتشغل.
func TestZ187MakefileTestTargetRuns(t *testing.T) {
	dir := t.TempDir()
	if err := writeFileForTest(dir, "Makefile", "test:\n\t@echo make-test-ran\n"); err != nil {
		t.Fatal(err)
	}
	g := gateTests(dir, dirSourcesForTest(t, dir))
	if !g.Applicable || !g.Passed {
		t.Fatalf("make test ماعدّاش: %+v", g)
	}
	if !strings.Contains(g.Note, "make test") {
		t.Fatalf("الأمر مش متسجل: %q", g.Note)
	}
}
