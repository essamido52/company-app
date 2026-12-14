// The verification tools the gates need (Go first) are the program's own business: when
// one is missing the program downloads the official build into its own folder and runs
// that copy. A missing tool is never a pass. The gates, the preflight and the acceptance
// check all ask toolPath, so they cannot disagree about what "installed" means, and the
// acceptance rule lives in one place: VerifyRequiredGates.

package app

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

// ToolDir is the folder where the program keeps the tools it installed itself. Empty
// means the program has no folder of its own and only PATH counts.
// toolsRoot: مكان أدوات البرنامج. بيتكتب **مرة واحدة** من main قبل ما أي goroutine
// تبدأ، ومابيتكتبش بعد كده ولا في newGateway ولا في التستات.
// z252: قبل كده newGateway كانت بتكتب المتغيّر العام ده، وtoolPath بتقراه من
// goroutines شغالة = race. اللي بيثبّت أدوات بقى بياخد المجلد كوسيط صريح.
var toolsRoot atomic.Value // string: مجلد الأدوات. الكتابة والقراءة آمنة على أي goroutine.

// SetToolsRoot: بيندا من main مرة واحدة في الشغل الحقيقي. التستات بتغيّره وترجّعه.
func SetToolsRoot(root string) {
	if root == "" {
		toolsRoot.Store("")
		return
	}
	toolsRoot.Store(filepath.Join(root, "tools"))
}

// ToolsRootNow: المجلد الحالي (فاضي = مفيش أدوات مثبتة، والبرنامج بيستخدم اللي في PATH).
func ToolsRootNow() string {
	if v, ok := toolsRoot.Load().(string); ok {
		return v
	}
	return ""
}

// toolchainBase is the official host the toolchain comes from. A test swaps it for a
// local server; nothing else writes it.
var toolchainBase = "https://go.dev"

// goToolVersion is the pinned official Go release the program installs.
var goToolVersion = "1.23.5"

// goProgressEvery is how many bytes pass between two progress lines, and goStallAfter is
// how long the transfer may go quiet before the program says it is waiting. Both are
// variables so a test can drive them without waiting 20 seconds.
// z250: الإعدادين دول بيتقرأوا من goroutine التقدم والمراقب، وبيتغيّروا في التستات.
// قراءة وكتابة عاديّة على متغيّر واحد من اتنين جوروتين = race حقيقي، فبقوا atomic
// وبيتقرأوا بس من خلال الدوال تحت.
var goProgressEvery atomic.Int64 // بايت بين كل سطر تقدم
var goStallAfter atomic.Int64    // مدة السكوت اللي بعدها بنقول «واقف» (نانوثانية)

func init() {
	goProgressEvery.Store(16 << 20)
	goStallAfter.Store(int64(20 * time.Second))
}

// goProgressStep / goStallWait: القراءة الوحيدة المسموحة للإعدادين.
func goProgressStep() int64      { return goProgressEvery.Load() }
func goStallWait() time.Duration { return time.Duration(goStallAfter.Load()) }
func setGoProgressKnobs(every int64, stall time.Duration) {
	goProgressEvery.Store(every)
	goStallAfter.Store(int64(stall))
}

// goProgressWriter reports the transfer while it happens, from the real Content-Length,
// so the owner sees movement instead of a still screen on a 100 MB download.
type goProgressWriter struct {
	w        io.Writer
	total    int64
	done     int64
	next     int64
	lastNano atomic.Int64
	logf     func(string)
}

func (p *goProgressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if n > 0 {
		p.done += int64(n)
		p.lastNano.Store(time.Now().UnixNano())
		if p.done >= p.next {
			p.next = p.done + goProgressStep()
			if p.total > 0 {
				p.logf(fmt.Sprintf("نزّل %d من %d ميجا", p.done>>20, p.total>>20))
			} else {
				p.logf(fmt.Sprintf("نزّل %d ميجا", p.done>>20))
			}
		}
	}
	return n, err
}

// watch says out loud when the transfer goes quiet, so a stalled network never looks like
// a frozen program.
func (p *goProgressWriter) watch(stop <-chan struct{}) {
	every := goStallWait() / 4
	if every < 20*time.Millisecond {
		every = 20 * time.Millisecond
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if time.Since(time.Unix(0, p.lastNano.Load())) >= goStallWait() {
				p.logf("التنزيل واقف — مستني…")
			}
		}
	}
}

func toolExe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// toolPath answers "is this tool installed, and which copy do we run?" in one place: the
// program's own copy first, then PATH.
func toolPath(name string) (string, bool) {
	if root := ToolsRootNow(); root != "" {
		for _, p := range []string{
			filepath.Join(root, name, "bin", toolExe(name)),
			filepath.Join(root, toolExe(name)),
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, true
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	return "", false
}

// toolAny is toolPath for a tool that carries more than one name on some systems.
func toolAny(names ...string) (string, bool) {
	for _, n := range names {
		if p, ok := toolPath(n); ok {
			return p, true
		}
	}
	return "", false
}

// RequiredTools lists the tools this project's gates need.
func RequiredTools(dir string, files []srcFile) []string {
	var out []string
	if hasFile(dir, "go.mod") && countExt(files, ".go") > 0 {
		out = append(out, "go")
	}
	if countExt(files, ".py") > 0 {
		out = append(out, "python3")
	}
	if countExt(files, ".js") > 0 {
		out = append(out, "node")
	}
	return out
}

// MissingTools returns the needed tools that cannot run here.
func MissingTools(dir string, files []srcFile) []string {
	var miss []string
	for _, t := range RequiredTools(dir, files) {
		ok := false
		if t == "python3" {
			_, ok = toolAny("python3", "python")
		} else {
			_, ok = toolPath(t)
		}
		if !ok {
			miss = append(miss, t)
		}
	}
	return miss
}

// VerifyRequiredGates is the one place that decides whether this code was really
// verified. MinPass is a counter, not a guarantee: the build and the tests must have
// actually run and passed, and a tool that is not installed can never count as a pass.
func VerifyRequiredGates(dir string, rs []GateResult) error {
	files := dirSourceFiles(dir)
	// the program's own gate set always carries build/tests/empty-funcs. A caller that
	// supplies its own list (a test harness) is checked by the same rule below: every
	// check it reports must have really run and passed.
	ownSet := false
	for _, r := range rs {
		if r.ID == "build" || r.ID == "tests" || r.ID == "empty-funcs" {
			ownSet = true
		}
	}
	if !ownSet {
		for _, r := range rs {
			if !r.Applicable || !r.Passed {
				return fmt.Errorf("القبول اتوقف: فحص «%s» ماتشغّلش أو فشل، ومفيش قبول لكود ماتحققش منه", r.Name)
			}
		}
		return nil
	}
	var need []string
	// the same conditions the gates themselves use: a gate is required only when this
	// project is the kind that runs it, never for a language the project does not use
	goProj := hasFile(dir, "go.mod") && countExt(files, ".go") > 0
	pyProj := countExt(files, ".py") > 0
	jsProj := countExt(files, ".js") > 0
	if goProj || pyProj || jsProj || hasFile(dir, "tsconfig.json") {
		need = append(need, "build")
	}
	goT, pyT := false, false
	for _, f := range files {
		if !f.IsTest {
			continue
		}
		if f.Ext == ".go" && goProj {
			goT = true
		}
		if f.Ext == ".py" && pyProj {
			pyT = true
		}
	}
	if goT || pyT {
		need = append(need, "tests")
	}
	for _, id := range need {
		var r *GateResult
		for i := range rs {
			if rs[i].ID == id {
				r = &rs[i]
			}
		}
		if r == nil {
			return fmt.Errorf("القبول اتوقف: فحص «%s» مش موجود أصلًا، ومفيش قبول لكود ماتحققش منه", gateName(id))
		}
		if !r.Applicable {
			if miss := MissingTools(dir, files); len(miss) > 0 {
				return fmt.Errorf("القبول اتوقف: أداة التحقق «%s» مش منصبة، فالكود ماتبناش ولا اتجرّب. البرنامج بينزّلها لوحده في مجلده من الموقع الرسمي؛ لو التنزيل فشل نزّلها بإيدك وبعدين شغّل النقطة تاني", strings.Join(miss, "، "))
			}
			return fmt.Errorf("القبول اتوقف: فحص «%s» ماتشغّلش خالص، ومفيش قبول لكود ماتحققش منه", r.Name)
		}
		if !r.Passed {
			why := ""
			if len(r.Findings) > 0 {
				why = ": " + r.Findings[0].Msg
			}
			return fmt.Errorf("القبول اتوقف: فحص «%s» فشل%s", r.Name, why)
		}
	}
	return nil
}

func gateName(id string) string {
	if id == "tests" {
		return "الاختبارات"
	}
	return "البناء"
}

// ensureTools installs what the gates need and is missing, before the gates run. Only Go
// is the program's to install; the rest it reports so the owner sees the real reason.
func (e *Engine) ensureTools(project, dir string, num int) {
	for _, t := range MissingTools(dir, dirSourceFiles(dir)) {
		if t != "go" {
			e.emit(project, "info", "الأدوات", "", num, "أداة التحقق «"+t+"» مش منصبة على الجهاز، والفحص اللي محتاجها مش هيتحسب ناجح")
			continue
		}
		e.emit(project, "info", "الأدوات", "", num, "أداة التحقق «go» مش منصبة — بننزّل نسخة Go الرسمية في مجلد البرنامج")
		p, err := InstallGo(e.g.toolDir, func(s string) { e.emit(project, "info", "الأدوات", "", num, s) })
		if err != nil {
			e.emit(project, "error", "الأدوات", "", num, "تنزيل Go فشل: "+err.Error())
			continue
		}
		e.emit(project, "info", "الأدوات", "", num, "Go جاهزة والبرنامج بيستخدمها: "+p)
	}
}

// dirSourceFiles lists the source files under a project folder, for the tool checks.
func dirSourceFiles(dir string) []srcFile {
	var out []srcFile
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "__pycache__" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".go" && ext != ".py" && ext != ".js" {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		slash := filepath.ToSlash(rel)
		out = append(out, srcFile{Rel: slash, Ext: ext,
			IsTest: strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "test_")})
		return nil
	})
	return out
}

type goReleaseFile struct {
	Filename string `json:"filename"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Kind     string `json:"kind"`
	SHA256   string `json:"sha256"`
}

// goArchiveName is the official archive for this machine.
func goArchiveName() string {
	ext := "tar.gz"
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		ext = "zip"
	}
	return "go" + goToolVersion + "." + runtime.GOOS + "-" + runtime.GOARCH + "." + ext
}

func toolGet(url string, timeout time.Duration) (*http.Response, error) {
	return (&http.Client{Timeout: timeout}).Get(url)
}

// officialGoSum reads the published sha256 for the archive from go.dev's own release list.
func officialGoSum(name string) (string, error) {
	resp, err := toolGet(toolchainBase+"/dl/?mode=json&include=all", time.Minute)
	if err != nil {
		return "", fmt.Errorf("مش قادر أوصل لصفحة تنزيل Go: %v", err)
	}
	defer resp.Body.Close()
	var rel []struct {
		Files []goReleaseFile `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rel); err != nil {
		return "", fmt.Errorf("قائمة تنزيل Go مش مفهومة: %v", err)
	}
	for _, r := range rel {
		for _, f := range r.Files {
			if f.Filename == name && f.Kind == "archive" && f.SHA256 != "" {
				return f.SHA256, nil
			}
		}
	}
	return "", fmt.Errorf("مفيش ملف %s في قائمة تنزيل Go الرسمية", name)
}

// InstallGo downloads the official Go toolchain into the program's own folder, checks it
// against the published sha256, unpacks it, and returns the go binary the gates will run.
func InstallGo(toolsDir string, logf func(string)) (string, error) {
	if toolsDir == "" {
		toolsDir = ToolsRootNow()
	}
	if logf == nil {
		logf = func(string) {}
	}
	if toolsDir == "" {
		return "", fmt.Errorf("مجلد أدوات البرنامج مش متحدد، مش قادر أثبّت Go")
	}
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		return "", err
	}
	name := goArchiveName()
	logf("بندوّر على بصمة SHA-256 الرسمية لـ " + name)
	sum, err := officialGoSum(name)
	if err != nil {
		return "", err
	}
	url := toolchainBase + "/dl/" + name
	logf("بننزّل " + url)
	resp, err := toolGet(url, 20*time.Minute)
	if err != nil {
		return "", fmt.Errorf("تنزيل Go فشل: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("تنزيل Go رجع %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp("", "zx-go-*"+filepath.Ext(name))
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	h := sha256.New()
	// the progress lines come from the real Content-Length, never a fixed guess
	pw := &goProgressWriter{w: io.MultiWriter(tmp, h), total: resp.ContentLength, next: 0, logf: logf}
	pw.lastNano.Store(time.Now().UnixNano())
	stopWatch := make(chan struct{})
	go pw.watch(stopWatch)
	n, err := io.Copy(pw, resp.Body)
	close(stopWatch)
	tmp.Close()
	if err != nil {
		return "", fmt.Errorf("تنزيل Go انقطع: %v", err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, sum) {
		return "", fmt.Errorf("بصمة الملف اللي نزل مش مطابقة للبصمة الرسمية (%s ≠ %s) — التنزيل اترفض", short(got), short(sum))
	}
	stage, err := os.MkdirTemp(toolsDir, ".stage-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if strings.HasSuffix(name, ".zip") {
		err = unzipInto(tmpName, stage)
	} else {
		err = untarInto(tmpName, stage)
	}
	if err != nil {
		return "", fmt.Errorf("فك ضغط Go فشل: %v", err)
	}
	dest := filepath.Join(toolsDir, "go")
	if _, err := os.Stat(dest); err == nil {
		os.RemoveAll(dest + ".old")
		if err := os.Rename(dest, dest+".old"); err != nil {
			return "", fmt.Errorf("مش قادر أستبدل نسخة Go القديمة: %v", err)
		}
	}
	if err := os.Rename(stage, dest); err != nil {
		return "", fmt.Errorf("تركيب Go فشل: %v", err)
	}
	p := filepath.Join(dest, "bin", toolExe("go"))
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("Go اتفك بس الملف التنفيذي مش موجود: %v", err)
	}
	os.Chmod(p, 0o755)
	logf(fmt.Sprintf("Go %s اتثبتت في %s (%d ميجا، البصمة مطابقة)", goToolVersion, dest, n>>20))
	return p, nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// unzipInto unpacks a zip archive, dropping the archive's top folder ("go/").
func unzipInto(file, dir string) error {
	zr, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		rel := stripTop(f.Name)
		if rel == "" {
			continue
		}
		full := filepath.Join(dir, rel)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(full, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0o644
		}
		err = writeFile(full, rc, mode)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// untarInto unpacks a .tar.gz archive, dropping the archive's top folder ("go/").
func untarInto(file, dir string) error {
	fh, err := os.Open(file)
	if err != nil {
		return err
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel := stripTop(h.Name)
		if rel == "" {
			continue
		}
		full := filepath.Join(dir, rel)
		if h.FileInfo().IsDir() {
			if err := os.MkdirAll(full, 0o755); err != nil {
				return err
			}
			continue
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		mode := h.FileInfo().Mode()
		if mode == 0 {
			mode = 0o644
		}
		if err := writeFile(full, tr, mode); err != nil {
			return err
		}
	}
}

func writeFile(full string, r io.Reader, mode os.FileMode) error {
	out, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, r)
	if err := out.Close(); err != nil {
		return err
	}
	return cerr
}

// stripTop removes the first path element of an archive entry and refuses escapes.
func stripTop(name string) string {
	name = filepath.ToSlash(name)
	parts := strings.SplitN(name, "/", 2)
	if len(parts) < 2 {
		return ""
	}
	rel := strings.TrimPrefix(parts[1], "/")
	if rel == "" || strings.Contains(rel, "..") {
		return ""
	}
	return filepath.FromSlash(rel)
}
