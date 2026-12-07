package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// nativeSelftestRig builds the two things the self-test needs to run for real: a
// fake GitHub releases API serving one native release whose asset is an actual
// zip, and an install dir laid out like the PyInstaller bundle
// (<install>/_internal/<backend>), so stageNativeUpdate's own completeness and
// smoke checks run exactly as they do on the owner's machine.
//
// serveAsset=false serves a release whose only asset is for another OS, which is
// the case that used to be reported as "no newer version".
func nativeSelftestRig(t *testing.T, tag string, badSum, serveAsset bool) (srv *httptest.Server, exePath string, zipBytes []byte) {
	t.Helper()
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	files := map[string][]byte{
		"Zaynox/_internal/zaynox-backend":    []byte("NEW-BACKEND-" + tag),
		"Zaynox/Zaynox.exe":                  []byte("SHELL"),
		"Zaynox/_internal/PySide6/libQt6.so": bytes.Repeat([]byte("q"), 4096),
	}
	for name, data := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes = zb.Bytes()
	sum := sha256.Sum256(zipBytes)
	sumHex := hex.EncodeToString(sum[:])
	if badSum {
		sumHex = strings.Repeat("0", 64)
	}
	// the asset name a native build asks for on this OS, independent of the package
	// var the test sets later
	asset := "Zaynox-" + runtime.GOOS + "-amd64-native.zip"
	if !serveAsset {
		asset = "Zaynox-otheros-amd64-native.zip"
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/me/app/releases"):
			fmt.Fprintf(w, `[{"tag_name":%q,"body":"ملاحظات","assets":[{"name":%q,"browser_download_url":%q},{"name":%q,"browser_download_url":%q}]}]`,
				tag, asset, srv.URL+"/dl/zip", asset+".sha256", srv.URL+"/dl/sum")
		case r.URL.Path == "/dl/zip":
			w.Write(zipBytes)
		case r.URL.Path == "/dl/sum":
			fmt.Fprintf(w, "%s  %s\n", sumHex, asset)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	exePath = filepath.Join(t.TempDir(), "inst", "_internal", "zaynox-backend")
	if err := os.MkdirAll(filepath.Dir(exePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exePath, []byte("OLD-BACKEND"), 0o755); err != nil {
		t.Fatal(err)
	}
	return srv, exePath, zipBytes
}

type selftestOut struct {
	OK      bool   `json:"ok"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Bytes   int    `json:"bytes"`
	Steps   []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	} `json:"steps"`
}

// runSelftest points the gateway at the fake release, makes the running build look
// like native-win-20 on a native install, and returns the handler's real answer.
func runSelftest(t *testing.T, srv *httptest.Server, exePath string) selftestOut {
	t.Helper()
	oldNative, oldVersion, oldExe := NativeUI, Version, exePathFn
	NativeUI, Version = "1", "native-win-20"
	exePathFn = func() (string, error) { return exePath, nil }
	t.Cleanup(func() { NativeUI, Version, exePathFn = oldNative, oldVersion, oldExe })

	g := testGW(t)
	if err := g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL, WebBase: srv.URL}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	g.handleUpdateSelfTest(rec, httptest.NewRequest("POST", "/api/update/selftest", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out selftestOut
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad json %q: %v", rec.Body.String(), err)
	}
	return out
}

// Step 1+2+3 of the self-test on a machine that is not Windows: the release asset
// for THIS platform downloads, its sha256 matches, and the bundle is staged with
// files byte-identical to what the server served. Nothing is swapped.
func TestUpdateSelfTestDownloadsVerifiesAndStages(t *testing.T) {
	srv, exePath, zipBytes := nativeSelftestRig(t, "native-win-40", false, true)
	out := runSelftest(t, srv, exePath)

	if !out.OK {
		t.Fatalf("self-test must pass: %+v", out)
	}
	if out.Latest != "native-win-40" || out.Bytes != len(zipBytes) {
		t.Fatalf("wrong numbers: latest=%q bytes=%d want %d", out.Latest, out.Bytes, len(zipBytes))
	}
	if len(out.Steps) != 4 {
		t.Fatalf("want 4 steps, got %+v", out.Steps)
	}
	for _, s := range out.Steps[:3] {
		if !s.OK || s.Note == "" {
			t.Fatalf("step %q must pass with a note: %+v", s.Name, s)
		}
	}
	if out.Steps[3].OK || !strings.Contains(out.Steps[3].Note, "مابيبدلش") {
		t.Fatalf("the swap step must stay stopped and say so: %+v", out.Steps[3])
	}
	if !strings.Contains(out.Steps[1].Note, fmt.Sprint(len(zipBytes))) {
		t.Fatalf("the download step must report the real byte count: %+v", out.Steps[1])
	}
	// the staged bundle is the served bundle, byte for byte
	install := filepath.Dir(filepath.Dir(exePath))
	staged := filepath.Join(install+".new", "_internal", "zaynox-backend")
	got, err := os.ReadFile(staged)
	if err != nil {
		t.Fatalf("staged backend missing: %v", err)
	}
	if string(got) != "NEW-BACKEND-native-win-40" {
		t.Fatalf("staged backend is %q", got)
	}
	lib, err := os.ReadFile(filepath.Join(install+".new", "_internal", "PySide6", "libQt6.so"))
	if err != nil || !bytes.Equal(lib, bytes.Repeat([]byte("q"), 4096)) {
		t.Fatalf("staged lib differs from the served zip: %v", err)
	}
	// the running build was not touched
	if b, _ := os.ReadFile(exePath); string(b) != "OLD-BACKEND" {
		t.Fatalf("the running build was modified: %q", b)
	}
	// and a swap helper was written inside the install folder, not run
	if _, err := os.Stat(filepath.Join(install, "Zaynox-swap.bat")); err != nil {
		t.Fatalf("swap helper missing: %v", err)
	}
}

// A wrong sha256 must be refused in Arabic and must stage nothing at all.
func TestUpdateSelfTestRejectsWrongHashAndStagesNothing(t *testing.T) {
	srv, exePath, _ := nativeSelftestRig(t, "native-win-40", true, true)
	out := runSelftest(t, srv, exePath)

	if out.OK {
		t.Fatalf("a bad hash must not pass: %+v", out)
	}
	if len(out.Steps) != 2 || !out.Steps[0].OK || out.Steps[1].OK {
		t.Fatalf("want check ok + download refused, got %+v", out.Steps)
	}
	if !strings.Contains(out.Steps[1].Note, "sha256") || !strings.Contains(out.Steps[1].Note, "اتلغى") {
		t.Fatalf("the refusal must name the hash and say it was cancelled: %q", out.Steps[1].Note)
	}
	install := filepath.Dir(filepath.Dir(exePath))
	if _, err := os.Stat(install + ".new"); !os.IsNotExist(err) {
		t.Fatalf("a rejected zip must leave nothing staged (stat err=%v)", err)
	}
}

// The bug from the Linux run: a newer release exists but ships no asset for this
// platform. The app must say exactly that, never "no newer version".
func TestUpdateSelfTestSaysAssetMissingNotNoNewerVersion(t *testing.T) {
	srv, exePath, _ := nativeSelftestRig(t, "native-win-40", false, false)
	out := runSelftest(t, srv, exePath)

	if out.OK || len(out.Steps) != 1 || out.Steps[0].OK {
		t.Fatalf("want a single failing check step, got %+v", out)
	}
	note := out.Steps[0].Note
	if strings.Contains(note, "مفيش نسخة أحدث") {
		t.Fatalf("wrong reason: %q", note)
	}
	if !strings.Contains(note, "native-win-40") || !strings.Contains(note, assetNames()[0]) {
		t.Fatalf("the note must name the release and the missing asset: %q", note)
	}
	if out.Latest != "native-win-40" {
		t.Fatalf("latest must still be reported: %+v", out)
	}
}

// The check itself (not just the self-test) carries the missing-asset reason, so
// the settings page shows why an available release installs nothing.
func TestCheckNativeReleaseWithNoAssetForThisOSExplains(t *testing.T) {
	srv, _, _ := nativeSelftestRig(t, "native-win-40", false, false)
	oldNative, oldVersion := NativeUI, Version
	NativeUI, Version = "1", "native-win-20"
	defer func() { NativeUI, Version = oldNative, oldVersion }()
	g := testGW(t)
	if err := g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL, WebBase: srv.URL}); err != nil {
		t.Fatal(err)
	}
	info := g.CheckUpdate()
	if info.Available {
		t.Fatalf("nothing is installable: %+v", info)
	}
	if info.Latest != "native-win-40" || !strings.Contains(info.Error, assetNames()[0]) {
		t.Fatalf("check must explain the missing asset: %+v", info)
	}
}

// A version not in bad-version.txt must be applied even when a different, older
// version IS marked bad: the mark is per exact version, never a block on updates.
func TestBadVersionMarkDoesNotBlockADifferentGoodVersion(t *testing.T) {
	srv, exePath, _ := nativeSelftestRig(t, "native-win-40", false, true)
	oldNative, oldVersion, oldExe := NativeUI, Version, exePathFn
	NativeUI, Version = "1", "native-win-20"
	exePathFn = func() (string, error) { return exePath, nil }
	oldSpawn, oldExit := spawnDetachedFn, exitFn
	spawned := ""
	spawnDetachedFn = func(s string) error { spawned = s; return nil }
	exitFn = func(int) {}
	defer func() {
		NativeUI, Version, exePathFn = oldNative, oldVersion, oldExe
		spawnDetachedFn, exitFn = oldSpawn, oldExit
	}()

	g := testGW(t)
	if err := g.saveUpdateCfg(UpdateConfig{Repo: "me/app", APIBase: srv.URL, WebBase: srv.URL}); err != nil {
		t.Fatal(err)
	}
	// native-win-31 failed to start once and was marked bad; native-win-40 is fine
	if err := os.MkdirAll(g.P.Data(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badVersionPath(g.P.Data()), []byte("native-win-31\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !g.isBadVersion("native-win-31") {
		t.Fatal("the mark must still work for the version it names")
	}
	if g.isBadVersion("native-win-40") {
		t.Fatal("a different version must never inherit the mark")
	}
	info, fail := g.autoUpdatePass(time.Time{})
	if !fail.IsZero() || info.Error != "" {
		t.Fatalf("the pass must not fail: info=%+v fail=%v", info, fail)
	}
	if spawned == "" {
		t.Fatal("a good version must be staged and handed to the swap helper despite the other mark")
	}
	if g.lastUpdate.Available != true || g.lastUpdate.Latest != "native-win-40" {
		t.Fatalf("banner state wrong: %+v", g.lastUpdate)
	}
}
