package app

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeEnv pins the OS and the executables that "exist" so shell selection and
// WSL detection are tested as pure logic, not by depending on this machine.
func fakeEnv(t *testing.T, goos string, existing ...string) {
	t.Helper()
	oldGoos, oldLook, oldExist := goosNow, lookPathFn, fileExistFn
	t.Cleanup(func() { goosNow, lookPathFn, fileExistFn = oldGoos, oldLook, oldExist })
	goosNow = goos
	set := map[string]bool{}
	for _, e := range existing {
		set[e] = true
	}
	lookPathFn = func(f string) (string, error) {
		if set[f] || set["*"] {
			return "/usr/bin/" + f, nil
		}
		return "", errors.New("not found")
	}
	fileExistFn = func(p string) bool { return set[p] }
}

func TestShellCommandPerOS(t *testing.T) {
	fakeEnv(t, "windows", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`)
	t.Setenv("ProgramFiles(x86)", `C:\Program Files (x86)`)
	pick, ok := shellCommand("http://127.0.0.1:8787")
	if !ok || !strings.Contains(pick.Name, "msedge.exe") || pick.Args[0] != "--app=http://127.0.0.1:8787" {
		t.Fatalf("windows must open an Edge app window: %+v", pick)
	}

	fakeEnv(t, "windows") // nothing installed: fall back to the plain browser
	if _, ok := shellCommand("http://x"); ok {
		t.Fatal("no browser means no app-window pick, the fallback handles it")
	}

	fakeEnv(t, "linux", "chromium")
	pick, ok = shellCommand("http://127.0.0.1:8787")
	if !ok || !strings.Contains(pick.Name, "chromium") || pick.Args[0] != "--app=http://127.0.0.1:8787" {
		t.Fatalf("linux must prefer a chromium app window: %+v", pick)
	}

	fakeEnv(t, "linux", "firefox") // firefox has no app mode: a new window is the best we get
	pick, ok = shellCommand("http://x")
	if !ok || pick.Args[0] != "--new-window" {
		t.Fatalf("firefox must get --new-window: %+v", pick)
	}

	fakeEnv(t, "linux", "xdg-open")
	pick, ok = shellCommand("http://x")
	if !ok || pick.Args[0] != "http://x" {
		t.Fatalf("xdg-open is the last resort: %+v", pick)
	}
}

func TestParseWSLDistrosUTF16(t *testing.T) {
	// wsl.exe -l -q prints UTF-16LE with a BOM
	ascii := "Ubuntu\r\nDebian\r\n"
	b := []byte{0xff, 0xfe}
	for _, r := range ascii {
		b = append(b, byte(r), 0)
	}
	d := parseWSLDistros(b)
	if len(d) != 2 || d[0] != "Ubuntu" || d[1] != "Debian" {
		t.Fatalf("%q", d)
	}
	if d := parseWSLDistros([]byte("Ubuntu\n")); len(d) != 1 || d[0] != "Ubuntu" {
		t.Fatalf("plain utf8 must also parse: %q", d)
	}
}

func TestDetectWSLStates(t *testing.T) {
	fakeEnv(t, "linux")
	if st := detectWSL(); st.State != "native-linux" {
		t.Fatalf("a linux build IS the second system: %+v", st)
	}

	fakeEnv(t, "windows") // no wsl.exe anywhere
	st := detectWSL()
	if st.State != "missing" || !strings.Contains(st.Note, "صلاحيات") {
		t.Fatalf("missing WSL must be honest about admin+reboot: %+v", st)
	}

	fakeEnv(t, "windows", "wsl.exe")
	oldRun := wslRunFn
	t.Cleanup(func() { wslRunFn = oldRun })
	wslRunFn = func(name string, args ...string) ([]byte, error) {
		if name != "wsl.exe" || len(args) != 2 || args[0] != "-l" {
			t.Fatalf("unexpected call %v %v", name, args)
		}
		return []byte("Ubuntu\n"), nil
	}
	st = detectWSL()
	if st.State != "installed" || len(st.Distros) != 1 || st.Distros[0] != "Ubuntu" {
		t.Fatalf("%+v", st)
	}

	wslRunFn = func(name string, args ...string) ([]byte, error) { return nil, errors.New("boom") }
	if st := detectWSL(); st.State != "missing" {
		t.Fatalf("a failing wsl.exe means not usable: %+v", st)
	}
}

func TestLinuxEndpoints(t *testing.T) {
	fakeEnv(t, "linux")
	g := testGW(t)
	mux := newMuxForOpsTest(g)
	g.registerDesktop(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/linux/status", nil))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var st wslStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || st.State != "native-linux" {
		t.Fatalf("%v %s", err, rec.Body)
	}

	rec = httptest.NewRecorder() // install is a Windows-only action, refused elsewhere
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/linux/install", nil))
	if rec.Code != 400 {
		t.Fatalf("install must be refused off Windows: %d", rec.Code)
	}
}

func TestLinuxOpInSnapshot(t *testing.T) {
	fakeEnv(t, "linux")
	wslCache.at = wslCache.at.Add(-1e10) // force fresh detection
	g := testGW(t)
	found := false
	for _, o := range g.opsSnapshot() {
		if o.ID == "linux" {
			found = true
			if o.State != "done" || o.Title == "" {
				t.Fatalf("native linux must show as present: %+v", o)
			}
		}
	}
	if !found {
		t.Fatal("linux op missing from the ops card")
	}
}

func TestAssetZipPerOS(t *testing.T) {
	got := assetNames()[0]
	if !strings.HasPrefix(got, "Zaynox-") || !strings.HasSuffix(got, "-amd64.zip") {
		t.Fatalf("asset name must name the OS: %s", got)
	}
	if assetNames()[1] != "CompanyApp-linux-amd64.zip" { // pre-rebrand fallback stays during the transition
		t.Fatalf("legacy asset must stay accepted: %v", assetNames())
	}
	if !strings.Contains(got, "linux") { // tests run on linux
		t.Fatalf("asset must match the current OS here: %s", got)
	}
}
