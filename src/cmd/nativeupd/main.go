// nativeupd proves the native Windows update path on a real Windows machine, end to end:
// it takes a REAL published bundle (the one an installed user is running), starts it as a
// process, points its own update check at a newer native release, and asserts the version
// that ends up installed. It fails when the install does not happen.
//
//	go run ./cmd/nativeupd -work C:\nx -old-url https://github.com/.../native-win-20/Zaynox-windows-amd64-native.zip \
//	    -old-tag native-win-20 -new-zip Zaynox-windows-amd64-native.zip -new-tag native-win-35 -bump native-win-36
//
// -bump builds a second bundle from the same artifact with only the backend rebuilt at that
// version, and hops again, so the second hop is the SHIPPED updater updating itself.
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
	bump := flag.String("bump", "", "optional second hop: rebuild the backend at this version and update again")
	srcDir := flag.String("src", ".", "source tree (module dir) used by -bump")
	wait := flag.Duration("wait", 5*time.Minute, "how long one hop may take")
	flag.Parse()
	if *work == "" || *oldTag == "" || *newZip == "" || *newTag == "" {
		fail("usage: nativeupd -work DIR -old-url URL -old-tag TAG -new-zip FILE -new-tag TAG [-bump TAG]")
	}
	if err := run(*work, *oldURL, *oldTag, *newZip, *newTag, *bump, *srcDir, *wait); err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Println("FAIL:", msg)
	os.Exit(1)
}

func run(work, oldURL, oldTag, newZipPath, newTag, bump, srcDir string, wait time.Duration) error {
	install := filepath.Join(work, "Zaynox")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	// 1. the real installed bundle, verified against its published checksum
	if oldURL != "" {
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
	}
	got, err := installedVersion(install)
	if err != nil {
		return err
	}
	if got != oldTag {
		return fmt.Errorf("installed bundle reports %q, expected %q", got, oldTag)
	}
	logf("installed version before the update: %s", got)

	// 2. hop one: the installed build must update itself to newTag, by itself
	if err := hop(work, install, newZipPath, newTag, wait, false); err != nil {
		return err
	}
	// 3. hop two (optional): the SHIPPED updater, updating itself
	if bump != "" {
		next, err := bumpBundle(newZipPath, bump, srcDir, filepath.Join(work, "next.zip"))
		if err != nil {
			return err
		}
		killApp()
		if err := hop(work, install, next, bump, wait, true); err != nil {
			return err
		}
	}
	logf("PASS: the installed bundle updated itself, no manual step")
	return nil
}

// hop serves one fake native release, starts the installed backend, and waits for the
// install to land. override lets a pinned build read the local source (the only test-only
// part; staging, the swap and the restart are the shipped code either way).
func hop(work, install, zipPath, tag string, wait time.Duration, override bool) error {
	zb, err := os.ReadFile(zipPath)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(zb)
	srv, base := newReleaseServer(zb, hex.EncodeToString(sum[:]), tag)
	defer srv.Close()
	logf("hop: installed build checks %s, release server %s", tag, base)

	home := filepath.Join(work, "home-"+tag)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	// the update source lives in <COMPANYAPP_HOME>/config, exactly where the installed
	// shell puts it (the bundle's own folder holds no config)
	cfg := map[string]any{"repo": "essamido52/company-app", "auto": true, "auto_set": true, "api_base": base, "web_base": base}
	cb, _ := json.MarshalIndent(cfg, "", " ")
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(home, "config", "update.json"), cb, 0o644); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	backend := filepath.Join(install, "_internal", "zaynox-backend.exe")
	env := append(os.Environ(),
		"COMPANYAPP_HOME="+home, "COMPANYAPP_PORT="+port, "COMPANYAPP_NOBROWSER=1")
	if override {
		env = append(env, "COMPANYAPP_UPDATE_SRC_OVERRIDE=1")
	}
	// through cmd.exe so the swap script's taskkill of the backend's parent cannot reach us
	c := exec.Command("cmd", "/c", `"`+backend+`"`)
	c.Env = env
	c.Dir = install
	if err := c.Start(); err != nil {
		return fmt.Errorf("start installed backend: %w", err)
	}
	defer func() { killApp() }()

	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(3 * time.Second)
		v, err := installedVersion(install)
		if err == nil && v == tag {
			logf("hop ok: installed version is now %s", v)
			return nil
		}
	}
	return fmt.Errorf("the update to %s never installed (installed bundle still reports %q)\n%s",
		tag, mustVersion(install), diagnostics(work, install))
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

func diagnostics(work, install string) string {
	var b strings.Builder
	for _, p := range []string{
		filepath.Join(work, "home-*", "data", "logs", "update.log"),
		filepath.Join(work, "home-*", "data", "logs", "restart.log"),
		install + "-swap.log",
	} {
		m, _ := filepath.Glob(p)
		for _, f := range m {
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			if len(lines) > 40 {
				lines = lines[len(lines)-40:]
			}
			fmt.Fprintf(&b, "\n== %s\n%s\n", f, strings.Join(lines, "\n"))
		}
	}
	if b.Len() == 0 {
		return "(no update.log / restart.log / swap log was written)"
	}
	return b.String()
}

// newReleaseServer answers the two requests the updater makes: the releases list and the
// asset downloads. Nothing else is served.
func newReleaseServer(zb []byte, sum, tag string) (*http.Server, string) {
	mux := http.NewServeMux()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	base := "http://" + ln.Addr().String()
	asset := base + "/dl/Zaynox-windows-amd64-native.zip"
	mux.HandleFunc("/repos/essamido52/company-app/releases", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{
			"tag_name": tag, "prerelease": true, "body": "native update proof",
			"assets": []map[string]string{
				{"name": "Zaynox-windows-amd64-native.zip", "browser_download_url": asset},
				{"name": "Zaynox-windows-amd64-native.zip.sha256", "browser_download_url": asset + ".sha256"},
			},
		}})
	})
	mux.HandleFunc("/dl/Zaynox-windows-amd64-native.zip", func(w http.ResponseWriter, r *http.Request) { w.Write(zb) })
	mux.HandleFunc("/dl/Zaynox-windows-amd64-native.zip.sha256", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sum + "\n")) })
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

// bumpBundle copies the artifact with only the backend rebuilt at another version, so the
// second hop updates into a bundle that is really newer.
func bumpBundle(in, version, srcDir, out string) (string, error) {
	exe := filepath.Join(filepath.Dir(out), "bumped-backend.exe")
	cmd := exec.Command("go", "build", "-trimpath",
		"-ldflags", "-s -w -H windowsgui -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.NativeUI=1 -X companyapp/app.Version="+version,
		"-o", exe, "./cmd/zaynox")
	cmd.Dir = srcDir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("build backend %s: %w", version, err)
	}
	newExe, err := os.ReadFile(exe)
	if err != nil {
		return "", err
	}
	zb, err := os.ReadFile(in)
	if err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	replaced := false
	for _, f := range zr.File {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method, Modified: f.Modified})
		if err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		if strings.EqualFold(filepath.Base(strings.ReplaceAll(f.Name, `\`, "/")), "zaynox-backend.exe") {
			data, replaced = newExe, true
		}
		if _, err := w.Write(data); err != nil {
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	if !replaced {
		return "", fmt.Errorf("the bundle has no zaynox-backend.exe to replace")
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
		return "", err
	}
	logf("built %s bundle from the artifact for the second hop", version)
	return out, nil
}

func killApp() {
	for _, img := range []string{"zaynox.exe", "zaynox-backend.exe"} {
		exec.Command("taskkill", "/IM", img, "/F").Run()
	}
}

func logf(f string, a ...any) { fmt.Printf("nativeupd: "+f+"\n", a...) }
