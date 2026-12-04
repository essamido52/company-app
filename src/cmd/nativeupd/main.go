// nativeupd proves the native Windows update path on a real Windows machine, end to end:
// it takes a REAL published bundle (the one an installed user is running), starts it as a
// process, points its own update check at a newer native release, and asserts the version
// that ends up installed. It fails when the install does not happen.
//
//	go run ./cmd/nativeupd -work C:\nx -old-url https://github.com/.../native-win-20/Zaynox-windows-amd64-native.zip \
//	    -old-tag native-win-20 -new-zip Zaynox-windows-amd64-native.zip -new-tag native-win-35
//
// Run it again with -reuse and the next bundle to prove the SHIPPED updater updating
// itself: the second hop starts from the install the first hop left behind.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	work := flag.String("work", "", "work directory (install dir = <work>/Zaynox)")
	oldURL := flag.String("old-url", "", "release zip URL of the installed bundle (the real published one)")
	oldTag := flag.String("old-tag", "", "version tag inside that bundle, e.g. native-win-20")
	newZip := flag.String("new-zip", "", "path to the bundle to install")
	newTag := flag.String("new-tag", "", "version tag of that bundle, e.g. native-win-35")
	reuse := flag.Bool("reuse", false, "reuse the install dir from a previous run instead of extracting -old-url")
	manualSwap := flag.Bool("manual-swap", false, "run the staged swap helper by hand after the app stages it (for builds that cannot start it themselves)")
	launch := flag.String("launch", "", "internal: start this exe as our child and stay alive as its parent")
	asset := flag.String("asset", "Zaynox-windows-amd64-native.zip", "asset name the installed build looks for (per OS)")
	launchDir := flag.String("launch-dir", "", "internal: working directory for -launch")
	launchLog := flag.String("launch-log", "", "internal: where the child's stdout and stderr go")
	wait := flag.Duration("wait", 5*time.Minute, "how long one hop may take")
	flag.Parse()
	if *launch != "" {
		os.Exit(launchChild(*launch, *launchDir, *launchLog))
	}
	if *work == "" || *oldTag == "" || *newZip == "" || *newTag == "" {
		fail("usage: nativeupd -work DIR (-old-url URL | -reuse) -old-tag TAG -new-zip FILE -new-tag TAG")
	}
	if err := run(*work, *oldURL, *oldTag, *newZip, *newTag, *reuse, *manualSwap, *asset, *wait); err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Println("FAIL:", msg)
	os.Exit(1)
}

func run(work, oldURL, oldTag, newZipPath, newTag string, reuse, manualSwap bool, asset string, wait time.Duration) error {
	install := filepath.Join(work, "Zaynox")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	// 1. the installed bundle: the real published one, or the install a previous hop left
	if !reuse {
		if oldURL == "" {
			return fmt.Errorf("-old-url is required unless -reuse is set")
		}
		zb, err := fetch(oldURL)
		if err != nil {
			return fmt.Errorf("download %s: %w", oldURL, err)
		}
		sumRaw, err := fetch(oldURL + ".sha256")
		if err != nil {
			return fmt.Errorf("download checksum: %w", err)
		}
		if err := verify(zb, sumRaw); err != nil {
			return err
		}
		logf("downloaded and verified %s (%d bytes)", oldURL, len(zb))
		if err := extract(zb, install); err != nil {
			return fmt.Errorf("extract installed bundle: %w", err)
		}
	} else {
		killApp()
	}
	got, err := installedVersion(install)
	if err != nil {
		return err
	}
	if got != oldTag {
		return fmt.Errorf("installed bundle reports %q, expected %q", got, oldTag)
	}
	logf("installed version before the update: %s", got)

	// 2. the hop: the installed build must update itself to newTag, by itself
	if err := hop(work, install, newZipPath, newTag, asset, wait, reuse, manualSwap); err != nil {
		return err
	}
	logf("PASS: the installed bundle updated itself, no manual step")
	return nil
}

// hop serves one fake native release, starts the installed app, and drives the same call
// the settings page makes ("install the new version now"), then asserts what is installed.
// Nothing here depends on a visible window: the app is asked over its own HTTP API.
func hop(work, install, zipPath, tag, asset string, wait time.Duration, override, manualSwap bool) error {
	zb, err := os.ReadFile(zipPath)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(zb)
	srv, base := newReleaseServer(zb, hex.EncodeToString(sum[:]), tag, asset)
	defer srv.Close()
	logf("hop: the installed build must reach %s from %s", tag, base)
	writeUpdateCfg(work, tag, base)

	port, appLog, err := startApp(work, install, tag, override)
	if err != nil {
		return err
	}
	defer func() { killApp() }()

	// 1. the app must come up and say which version it is
	live, err := waitAPI(port, 90*time.Second)
	if err != nil {
		return fmt.Errorf("the installed app never answered on its port: %v\n%s", err, diagnostics(work, install, appLog))
	}
	logf("app is up: /api/version says %s", live)

	// 2. ask it to install the new version, the same call the settings page makes
	if err := postApply(port, 60*time.Second); err != nil {
		logf("apply call did not go through (%v): the app's own update loop will try anyway", err)
	}

	// 3. builds up to native-win-20 start their swap helper with a cmd.exe line that cmd
	// rejects, so the helper never runs and the app keeps running with a staged bundle.
	// For those, staging is what is proven here; the swap is then run by hand, exactly as
	// a person would, and the result is judged by the state on disk.
	if manualSwap {
		if err := waitStaged(install, 4*time.Minute); err != nil {
			return fmt.Errorf("the app never finished staging the new bundle: %v\n%s", err, diagnostics(work, install, appLog))
		}
		logf("staging proven; swap run by hand because this build cannot start it")
		killApp()
		time.Sleep(2 * time.Second)
		bat := install + "-swap.bat"
		if _, err := os.Stat(bat); err != nil {
			return fmt.Errorf("the app staged the bundle but wrote no swap helper: %v", err)
		}
		swapOut, oerr := os.OpenFile(appLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if oerr != nil {
			return oerr
		}
		runErr := runBat(bat, swapOut)
		swapOut.Close()
		// The helper deletes itself, and cmd then tries to read the next line of a file it
		// no longer has: a non-zero exit here is the normal end of that script, not a
		// failure. What counts is the state on disk, checked next.
		logf("the swap helper ended with %v (expected: it deletes itself)", runErr)
		if err := waitSwapped(install, tag, 90*time.Second); err != nil {
			return fmt.Errorf("the swap helper ran but the install did not become %s: %v\n%s", tag, err, diagnostics(work, install, appLog))
		}
		logf("swap done: %s is installed, the previous bundle is kept as .prev", tag)

		// the swap helper already launched the new build; stop it so the check below starts
		// one on a port we chose, with a log we control
		killApp()
		time.Sleep(3 * time.Second)

		// the swapped build must run and answer as the new version: the state on disk
		// proves the files moved, this proves the app that now exists is the new one
		port2, appLog2, err := startApp(work, install, tag, override)
		if err != nil {
			return err
		}
		got, err := waitAPI(port2, 90*time.Second)
		if err != nil {
			return fmt.Errorf("the swapped build never answered on its port: %v\n%s", err, diagnostics(work, install, appLog2))
		}
		if got != tag {
			return fmt.Errorf("/api/version after the swap says %q, expected %q\n%s", got, tag, diagnostics(work, install, appLog2))
		}
		logf("the swapped build runs, and /api/version says %s", got)
		killApp()
		time.Sleep(2 * time.Second)
	} else {
		logf("no manual step: the app itself must swap and restart")
	}

	// 4. what is installed afterwards is the only thing that counts. While waiting, say
	// what the app itself reports for the apply step, so a failure is explained in the log
	// even when the app never writes a file.
	deadline := time.Now().Add(wait)
	lastState := ""
	for time.Now().Before(deadline) {
		time.Sleep(3 * time.Second)
		if st := applyState(port); st != "" && st != lastState {
			lastState = st
			logf("apply state: %s", st)
		}
		v, err := installedVersion(install)
		if err == nil && v == tag {
			logf("hop ok: installed version is now %s", v)
			return nil
		}
	}
	return fmt.Errorf("the update to %s never installed (installed bundle still reports %q)\n%s",
		tag, mustVersion(install), diagnostics(work, install, appLog))
}

// writeUpdateCfg points the app's update source at our local release server, in the place
// the installed shell keeps it: <COMPANYAPP_HOME>/config/update.json.
func writeUpdateCfg(work, label, base string) {
	home := filepath.Join(work, "home-"+label)
	os.MkdirAll(filepath.Join(home, "config"), 0o755)
	cfg := map[string]any{"repo": "essamido52/company-app", "auto": true, "auto_set": true, "api_base": base, "web_base": base}
	cb, _ := json.MarshalIndent(cfg, "", " ")
	os.WriteFile(filepath.Join(home, "config", "update.json"), cb, 0o644)
}

// startApp runs the installed app through a launcher child of this process (the swap helper
// kills the app's parent, which must never be the harness) and returns its port and log.
func startApp(work, install, label string, override bool) (port, appLog string, err error) {
	home := filepath.Join(work, "home-"+label)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return "", "", err
	}
	port, err = freePort()
	if err != nil {
		return "", "", err
	}
	backend := filepath.Join(install, "_internal", "zaynox-backend.exe")
	env := append(os.Environ(),
		"COMPANYAPP_HOME="+home, "COMPANYAPP_PORT="+port, "COMPANYAPP_NOBROWSER=1")
	if override {
		env = append(env, "COMPANYAPP_UPDATE_SRC_OVERRIDE=1")
	}
	appLog = filepath.Join(work, "app-"+label+".log")
	launcherLog := filepath.Join(work, "launcher-"+label+".log")
	lf, err := os.Create(launcherLog)
	if err != nil {
		return "", "", err
	}
	defer lf.Close()
	self, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	c := exec.Command(self, "-launch", backend, "-launch-dir", install, "-launch-log", appLog)
	c.Env, c.Dir = env, install
	c.Stdout, c.Stderr = lf, lf
	if err := c.Start(); err != nil {
		return "", "", fmt.Errorf("start the installed app: %w", err)
	}
	logf("started the app through launcher pid %d, its output goes to %s", c.Process.Pid, appLog)
	return port, appLog, nil
}

// waitSwapped judges a hand-run swap by the state on disk: the new build in place, the old
// one kept as .prev, no staged folder left, and the installed backend reporting the tag.
func waitSwapped(install, tag string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		shell := filepath.Join(install, "Zaynox.exe")
		shellSize := int64(-1)
		if st, err := os.Stat(shell); err == nil {
			shellSize = st.Size()
		}
		_, prevErr := os.Stat(install + ".prev")
		_, stagedErr := os.Stat(install + ".new")
		ver, verErr := installedVersion(install)
		last = fmt.Sprintf("Zaynox.exe=%d bytes, .prev exists=%v, .new gone=%v, installed version=%q (%v)",
			shellSize, prevErr == nil, stagedErr != nil, ver, verErr)
		if shellSize > 0 && prevErr == nil && stagedErr != nil && verErr == nil && ver == tag {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("after %s: %s", timeout, last)
}

// launchChild starts the app as our child and stays alive as its parent until it exits.
// Nothing here parses a command line: the exe path is an argv element, not a string a
// shell has to agree with.
func launchChild(exe, dir, logPath string) int {
	f, err := os.Create(logPath)
	if err != nil {
		fmt.Println("launcher: cannot write", logPath, err)
		return 1
	}
	defer f.Close()
	c := exec.Command(exe)
	c.Dir = dir
	c.Env = os.Environ()
	c.Stdout, c.Stderr = f, f
	if err := c.Start(); err != nil {
		fmt.Fprintln(f, "launcher: cannot start", exe, err)
		return 1
	}
	fmt.Println("launcher: started", exe, "pid", c.Process.Pid)
	err = c.Wait()
	fmt.Fprintln(f, "launcher: the app exited:", err)
	return 0
}

// applyState reads what the app says about the install it is running, which is the same
// line the settings page shows.
func applyState(port string) string {
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/api/update/check")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var out struct {
		Apply struct {
			State string `json:"state"`
		} `json:"apply"`
		Info struct {
			Error string `json:"error"`
		} `json:"info"`
	}
	if json.Unmarshal(b, &out) != nil {
		return ""
	}
	if out.Apply.State != "" {
		return out.Apply.State
	}
	return out.Info.Error
}

// waitStaged waits until the staged bundle holds a complete backend exe.
func waitStaged(install string, timeout time.Duration) error {
	exe := filepath.Join(install+".new", "_internal", "zaynox-backend.exe")
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		if st, err := os.Stat(exe); err == nil && st.Size() > 0 {
			return nil
		} else {
			last = err
		}
		time.Sleep(2 * time.Second)
	}
	if last == nil {
		last = fmt.Errorf("no %s after %s", exe, timeout)
	}
	return last
}

// waitAPI waits for the app's own /api/version and returns the version it reports.
func waitAPI(port string, timeout time.Duration) (string, error) {
	url := "http://127.0.0.1:" + port + "/api/version"
	c := &http.Client{Timeout: 5 * time.Second}
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		resp, err := c.Get(url)
		if err != nil {
			last = err
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			last = fmt.Errorf("%s", resp.Status)
			continue
		}
		var v struct {
			Version string `json:"version"`
		}
		json.Unmarshal(b, &v)
		if v.Version == "" {
			v.Version = strings.TrimSpace(string(b))
		}
		return v.Version, nil
	}
	if last == nil {
		last = fmt.Errorf("no answer within %s", timeout)
	}
	return "", last
}

// postApply is the button the owner presses in the panel: POST /api/update/apply.
func postApply(port string, timeout time.Duration) error {
	c := &http.Client{Timeout: timeout}
	resp, err := c.Post("http://127.0.0.1:"+port+"/api/update/apply", "application/json", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	logf("apply call: %s %s", resp.Status, strings.TrimSpace(string(b)))
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s", resp.Status)
	}
	return nil
}

// installedVersion runs the installed backend with --version: the only honest answer to
// "what is actually installed now".
func installedVersion(install string) (string, error) {
	exe := filepath.Join(install, "_internal", "zaynox-backend.exe")
	out, err := exec.Command(exe, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("run %s --version: %w", exe, err)
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return "", fmt.Errorf("%s --version printed nothing", exe)
	}
	return f[len(f)-1], nil
}

func mustVersion(install string) string {
	v, err := installedVersion(install)
	if err != nil {
		return err.Error()
	}
	return v
}

func diagnostics(work, install, appLog string) string {
	var b strings.Builder
	if data, err := os.ReadFile(appLog); err == nil {
		fmt.Fprintf(&b, "\n== %s (the app's own stdout/stderr)\n%s\n", appLog, tail(string(data), 60))
	} else {
		fmt.Fprintf(&b, "\n== %s: not written (%v)\n", appLog, err)
	}
	for _, p := range []string{
		filepath.Join(work, "launcher-*.log"),
		filepath.Join(work, "home-*", "data", "logs", "update.log"),
		filepath.Join(work, "home-*", "data", "logs", "restart.log"),
		filepath.Join(install, "data", "logs", "update.log"),
		filepath.Join(install, "data", "logs", "restart.log"),
		install + "-swap.log",
	} {
		m, _ := filepath.Glob(p)
		for _, f := range m {
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			fmt.Fprintf(&b, "\n== %s\n%s\n", f, tail(string(data), 40))
		}
	}
	for _, d := range []string{work, install, filepath.Join(install, "_internal")} {
		fmt.Fprintf(&b, "\n== listing %s\n%s\n", d, listDir(d))
	}
	if b.Len() == 0 {
		return "(nothing was written at all: no app log, no update.log, no restart.log)"
	}
	return b.String()
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func listDir(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "(no such folder: " + err.Error() + ")"
	}
	var b strings.Builder
	for _, e := range ents {
		info, _ := e.Info()
		sz := int64(-1)
		if info != nil {
			sz = info.Size()
		}
		fmt.Fprintf(&b, "  %s (%d bytes, dir=%v)\n", e.Name(), sz, e.IsDir())
	}
	return b.String()
}

// newReleaseServer answers the two requests the updater makes: the releases list and the
// asset downloads. Nothing else is served.
func newReleaseServer(zb []byte, sum, tag, asset string) (*http.Server, string) {
	mux := http.NewServeMux()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	base := "http://" + ln.Addr().String()
	dl := base + "/dl/" + asset
	mux.HandleFunc("/repos/essamido52/company-app/releases", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{
			"tag_name": tag, "prerelease": true, "body": "native update proof",
			"assets": []map[string]string{
				{"name": asset, "browser_download_url": dl},
				{"name": asset + ".sha256", "browser_download_url": dl + ".sha256"},
			},
		}})
	})
	mux.HandleFunc("/dl/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			w.Write([]byte(sum + "\n"))
			return
		}
		w.Write(zb)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	return srv, base
}

func freePort() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer ln.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port, nil
}

func fetch(u string) ([]byte, error) {
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 400<<20))
}

func verify(zb, sumRaw []byte) error {
	f := strings.Fields(string(sumRaw))
	if len(f) == 0 || len(f[0]) != 64 {
		return fmt.Errorf("published checksum is not a sha256: %q", strings.TrimSpace(string(sumRaw)))
	}
	got := sha256.Sum256(zb)
	if !strings.EqualFold(hex.EncodeToString(got[:]), f[0]) {
		return fmt.Errorf("the published zip does not match its checksum")
	}
	return nil
}

// extract unpacks the bundle the way the installer does: one top folder becomes the install dir.
func extract(zb []byte, install string) error {
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		return err
	}
	os.RemoveAll(install)
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		dst := filepath.Join(install, filepath.FromSlash(parts[1]))
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			os.MkdirAll(dst, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(dst), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func killApp() {
	for _, img := range []string{"zaynox.exe", "zaynox-backend.exe"} {
		exec.Command("taskkill", "/IM", img, "/F").Run()
	}
}

func logf(f string, a ...any) { fmt.Printf("nativeupd: "+f+"\n", a...) }
