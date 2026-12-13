package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// 187: مو طلب تشغيل البناء والتستات لأي لغة، مش Go وNode وبس. الجدول ده هو المصدر
// الواحد: كل نوع مشروع، إزاي بيتعرف عليه، والأوامر اللي بتتشغل له. أي أمر بيتسجل
// بالأمر وكود الخروج وأول ١٠ أسطر، والأداة الناقصة بتقول «مش موجودة» وتخلي الفحص
// غير متحقق (مش فشل كاذب ولا نجاح كاذب).

// projStep is one command a project kind needs.
type projStep struct {
	Tool    string
	Args    []string
	Label   string // الأمر كما يتكتب في اللوج
	Timeout time.Duration
}

// projectRunner is one kind of project and the commands that build and test it.
type projectRunner struct {
	Kind    string
	Files   []string // وجود أي واحد منهم معناه النوع ده
	AnyExt  []string // أو وجود ملفات بالامتدادات دي
	Install []projStep
	Build   []projStep
	Test    []projStep
	NoTest  string // السبب لما النوع مالوش أمر تست
	Extra   func(dir string) bool
	DirExt  []string // أو ملفات بالامتدادات دي في أي مكان تحت المجلد
}

func step(tool string, d time.Duration, args ...string) projStep {
	return projStep{Tool: tool, Args: args, Label: tool + " " + strings.Join(args, " "), Timeout: d}
}

// runners is every project kind the program knows how to build and test.
var runners = []projectRunner{
	{Kind: "Go", Files: []string{"go.mod"},
		Build:  []projStep{step("go", 3*time.Minute, "build", "./...")},
		Test:   []projStep{step("go", 5*time.Minute, "test", "./...")},
		NoTest: "مفيش ولا اختبار في المشروع"},
	{Kind: "Node", Files: []string{"package.json"},
		Install: []projStep{step("npm", 5*time.Minute, "install", "--no-audit", "--no-fund")},
		Test:    []projStep{step("npm", 5*time.Minute, "test", "--silent")},
		NoTest:  "مفيش سكربت test في package.json"},
	{Kind: "Python", Files: []string{"pyproject.toml", "setup.py", "requirements.txt"}, AnyExt: []string{".py"},
		Build: []projStep{step("python3", 2*time.Minute, "-m", "compileall", "-q", ".")},
		Test: []projStep{step("python3", 5*time.Minute, "-m", "pytest", "-q"),
			step("python3", 5*time.Minute, "-m", "unittest", "discover", "-q")},
		NoTest: "مفيش اختبارات Python في المشروع"},
	{Kind: "Rust", Files: []string{"Cargo.toml"},
		Build: []projStep{step("cargo", 10*time.Minute, "build")},
		Test:  []projStep{step("cargo", 10*time.Minute, "test")}},
	{Kind: "Maven", Files: []string{"pom.xml"},
		Build: []projStep{step("mvn", 10*time.Minute, "-q", "-DskipTests", "package")},
		Test:  []projStep{step("mvn", 10*time.Minute, "-q", "test")}},
	{Kind: "Gradle", Files: []string{"build.gradle", "build.gradle.kts"},
		Build: []projStep{step("gradle", 10*time.Minute, "build", "-x", "test")},
		Test:  []projStep{step("gradle", 10*time.Minute, "test")}},
	{Kind: ".NET", DirExt: []string{".csproj", ".sln"},
		Build: []projStep{step("dotnet", 10*time.Minute, "build")},
		Test:  []projStep{step("dotnet", 10*time.Minute, "test")}},
	{Kind: "Ruby", Files: []string{"Gemfile"},
		Test: []projStep{step("bundle", 10*time.Minute, "exec", "rspec"), step("bundle", 10*time.Minute, "exec", "rake", "test")}},
	{Kind: "PHP", Files: []string{"composer.json"},
		Install: []projStep{step("composer", 10*time.Minute, "install", "--no-interaction")},
		Test:    []projStep{step("vendor/bin/phpunit", 10*time.Minute)}},
	{Kind: "Elixir", Files: []string{"mix.exs"},
		Test: []projStep{step("mix", 10*time.Minute, "test")}},
	{Kind: "Dart", Files: []string{"pubspec.yaml"},
		Test: []projStep{step("dart", 10*time.Minute, "test")}},
	{Kind: "Swift", Files: []string{"Package.swift"},
		Test: []projStep{step("swift", 10*time.Minute, "test")}},
	{Kind: "CMake", Files: []string{"CMakeLists.txt"},
		Build: []projStep{step("cmake", 10*time.Minute, "--build", "build")},
		Test:  []projStep{step("ctest", 10*time.Minute, "--output-on-failure")}},
	{Kind: "Make", Files: []string{"Makefile"},
		Build: []projStep{step("make", 10*time.Minute)},
		Test:  []projStep{step("make", 10*time.Minute, "test")}},
	{Kind: "script", Files: []string{"test.sh", "run_tests.sh"},
		Test: []projStep{step("sh", 10*time.Minute, "test.sh")}},
}

// toolDownload is the one place that knows where a missing tool is installed from.
// 188: الرسالة اللي بتظهر للمستخدم لازم تقول اسم الأداة والرابط الرسمي.
var toolDownload = map[string]string{
	"go":                 "نزّل Go من https://go.dev/dl",
	"npm":                "نزّل Node من https://nodejs.org",
	"npm.cmd":            "نزّل Node من https://nodejs.org",
	"node":               "نزّل Node من https://nodejs.org",
	"python3":            "من https://python.org/downloads",
	"python":             "من https://python.org/downloads",
	"cargo":              "نزّل Rust من https://rustup.rs",
	"mvn":                "Maven من https://maven.apache.org/download.cgi",
	"gradle":             "من https://gradle.org/install",
	"dotnet":             "من https://dotnet.microsoft.com/download",
	"bundle":             "Ruby من https://rubyinstaller.org",
	"composer":           "من https://getcomposer.org/download",
	"mix":                "Elixir من https://elixir-lang.org/install.html",
	"dart":               "من https://dart.dev/get-dart",
	"swift":              "من https://swift.org/download",
	"cmake":              "من https://cmake.org/download",
	"ctest":              "من https://cmake.org/download",
	"make":               "من https://www.gnu.org/software/make",
	"php":                "من https://www.php.net/downloads",
	"vendor/bin/phpunit": "PHPUnit من https://phpunit.de/getting-started/phpunit-10.html",
}

// isMissingToolErr says whether a failure means "the tool is not there" rather than
// "the tool ran and the project is wrong": exit 127, or the shell's own wording.
func isMissingToolErr(out string, err error) bool {
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 127 {
		return true
	}
	l := strings.ToLower(out)
	return strings.Contains(l, "command not found") || strings.Contains(l, "is not recognized") ||
		strings.Contains(l, "no such file or directory") || strings.Contains(l, "cannot find the file")
}

// toolMissingMsg is the one sentence the owner reads when a tool is not installed.
func toolMissingMsg(tool string) string {
	if hint, ok := toolDownload[tool]; ok {
		return tool + " مش منصب — " + hint
	}
	return tool + " مش منصب — نزّله من موقع الأداة الرسمي"
}

// dirHasExt reports whether any file under dir (shallow) has one of these extensions.
func dirHasExt(dir string, exts ...string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d != nil && d.IsDir() {
			if p != dir && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		for _, e := range exts {
			if strings.EqualFold(filepath.Ext(p), e) {
				found = true
			}
		}
		return nil
	})
	return found
}

// pickRunner returns the runner that matches this project folder.
func pickRunner(dir string, files []srcFile) (projectRunner, bool) {
	for _, r := range runners {
		for _, f := range r.Files {
			if hasFile(dir, f) {
				if r.Kind == "script" && f == "run_tests.sh" && !hasFile(dir, "test.sh") {
					r.Test = []projStep{step("sh", 10*time.Minute, "run_tests.sh")}
				}
				return r, true
			}
		}
		if len(r.DirExt) > 0 && dirHasExt(dir, r.DirExt...) {
			return r, true
		}
		for _, ext := range r.AnyExt {
			for _, f := range files {
				if strings.EqualFold(filepath.Ext(f.Rel), ext) {
					return r, true
				}
			}
		}
	}
	return projectRunner{}, false
}

// hasTestScript says whether a Node project really has a test script, so a missing
// script is reported plainly instead of failing.
func hasTestScript(dir string) bool {
	ok, _ := nodeTestScript(dir)
	return ok
}

// runProjectSteps runs one list of steps and reports every one of them: the command,
// the exit code and the first ten lines. A missing tool is unverified, never a pass.
func runProjectSteps(g *GateResult, dir string, steps []projStep, notes *[]string) {
	for _, st := range steps {
		if _, ok := toolPath(st.Tool); !ok && !strings.Contains(st.Tool, "/") {
			g.Unverified = true
			g.Why = toolMissingMsg(st.Tool)
			*notes = append(*notes, g.Why)
			return
		}
		out, err, ran := run(dir, st.Timeout, st.Tool, st.Args...)
		if !ran {
			g.Unverified = true
			g.Why = toolMissingMsg(st.Tool)
			*notes = append(*notes, g.Why)
			return
		}
		if err != nil && isMissingToolErr(out, err) {
			// 190: الأداة ممكن تكون في PATH وبرضه مش قابلة للتشغيل. الحكم على كود
			// الخروج ١٢٧ أو نص «command not found»، مش على وجودها في PATH بس.
			g.Unverified = true
			g.Why = toolMissingMsg(st.Tool)
			*notes = append(*notes, g.Why)
			return
		}
		g.Applicable = true
		if err != nil {
			// 187: أمر التست التاني (unittest بدل pytest) بيتجرب لو الأول مش منصب
			if strings.Contains(out, "No module named") && len(steps) > 1 {
				*notes = append(*notes, st.Label+" مش منصب، بنجرب اللي بعده")
				continue
			}
			g.Findings = append(g.Findings, Finding{"", 0, st.Label + " فشل: " + failText(st.Label, out, err)})
			return
		}
		*notes = append(*notes, st.Label+" — exit 0\n"+headLines(out, 10))
		return
	}
}

// projectTestSteps is the test list for this project, with the Node/Python special
// cases applied (no test script, no test files) so the message is honest.
func projectTestSteps(dir string, files []srcFile, r projectRunner) ([]projStep, string) {
	switch r.Kind {
	case "Node":
		if !hasTestScript(dir) {
			return nil, r.NoTest
		}
		if !isDir(filepath.Join(dir, "node_modules")) {
			return append(append([]projStep{}, r.Install...), r.Test...), ""
		}
		return r.Test, ""
	case "Go":
		has := false
		for _, f := range files {
			if f.IsTest && f.Ext == ".go" {
				has = true
			}
		}
		if !has {
			return nil, r.NoTest
		}
		return r.Test, ""
	case "Python":
		has := false
		for _, f := range files {
			if f.IsTest || strings.HasPrefix(strings.ToLower(filepath.Base(f.Rel)), "test_") {
				has = true
			}
		}
		if !has && !hasFile(dir, "pytest.ini") && !hasFile(dir, "pyproject.toml") {
			return nil, r.NoTest
		}
		return r.Test, ""
	}
	return r.Test, ""
}

// osDirEmpty is a tiny helper for the "nothing to check" case.
func osDirEmpty(dir string) bool {
	ents, err := os.ReadDir(dir)
	return err == nil && len(ents) == 0
}
