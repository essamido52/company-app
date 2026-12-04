package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// backslashZip is the shape the published bundles had: backslashes and one directory entry.
func backslashZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	add(`Zaynox\Zaynox.exe`, "shell")
	add(`Zaynox\_internal\zaynox-backend.exe`, "backend")
	add(`Zaynox\_internal\PySide6\plugins\`, "")
	add(`Zaynox\_internal\PySide6\plugins\generic\qtuiotouchplugin.dll`, "dll")
	zw.Close()
	return buf.Bytes()
}

// The harness must lay the real bundle out exactly as the installer does, or the proof
// would be proving the wrong thing.
func TestExtractUnpacksTheRealShape(t *testing.T) {
	install := filepath.Join(t.TempDir(), "Zaynox")
	if err := extract(backslashZip(t), install); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		"Zaynox.exe",
		"_internal/zaynox-backend.exe",
		"_internal/PySide6/plugins/generic/qtuiotouchplugin.dll",
	} {
		if _, err := os.Stat(filepath.Join(install, filepath.FromSlash(f))); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	fi, err := os.Stat(filepath.Join(install, "_internal", "PySide6", "plugins"))
	if err != nil || !fi.IsDir() {
		t.Fatalf("plugins must be a directory: %v %v", fi, err)
	}
}

// The release server must answer the exact request the updater makes, with the asset
// names it looks for, or the hop fails for a reason that has nothing to do with the app.
func TestReleaseServerAnswersTheUpdater(t *testing.T) {
	zb := backslashZip(t)
	sum := sha256.Sum256(zb)
	srv, base := newReleaseServer(zb, hex.EncodeToString(sum[:]), "native-win-36", "Zaynox-windows-amd64-native.zip")
	defer srv.Close()

	resp, err := http.Get(base + "/repos/essamido52/company-app/releases?per_page=10")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rels []struct {
		Tag    string `json:"tag_name"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rels); err != nil {
		t.Fatal(err)
	}
	if len(rels) != 1 || rels[0].Tag != "native-win-36" {
		t.Fatalf("bad release list: %+v", rels)
	}
	names := map[string]string{}
	for _, a := range rels[0].Assets {
		names[a.Name] = a.URL
	}
	for _, want := range []string{"Zaynox-windows-amd64-native.zip", "Zaynox-windows-amd64-native.zip.sha256"} {
		u, ok := names[want]
		if !ok {
			t.Fatalf("the releases list is missing %s", want)
		}
		r, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if len(b) == 0 {
			t.Fatalf("%s served nothing", want)
		}
		if strings.HasSuffix(want, ".sha256") && !strings.Contains(string(b), hex.EncodeToString(sum[:])) {
			t.Fatalf("the checksum asset does not carry the real sum: %q", string(b))
		}
	}
}

func TestVerifyRejectsAWrongChecksum(t *testing.T) {
	zb := []byte("payload")
	if err := verify(zb, []byte(strings.Repeat("a", 64)+"\n")); err == nil {
		t.Fatal("a wrong checksum must be refused")
	}
	sum := sha256.Sum256(zb)
	if err := verify(zb, []byte(hex.EncodeToString(sum[:])+"\n")); err != nil {
		t.Fatalf("the real checksum must pass: %v", err)
	}
	if err := verify(zb, []byte("not-a-sum\n")); err == nil {
		t.Fatal("a malformed checksum must be refused")
	}
}
