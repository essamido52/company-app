//go:build zxlive

// This file is a live probe against the real release channel, so it only builds with
// -tags zxlive: the normal gate must never touch the network or spend a rate limit.
// Run it by hand: go test -tags zxlive -run TestLiveReleaseChannel ./app

package app

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// TestLiveReleaseChannel asks the real GitHub the question the installed build asks, so a
// release that the installed updater cannot see is caught BEFORE anyone is told to wait for it.
// Skipped unless ZX_LIVE_UPDATE_CHECK=1 (it needs the network, so it is not part of the gate).
//
//	ZX_LIVE_UPDATE_CHECK=1 ZX_LIVE_VERSION=0.12.4 go test -run TestLiveReleaseChannel -v ./app
//
// ZX_LIVE_VERSION is the version of the build that is installed (default: this source's Version).
// With ZX_LIVE_EXPECT=available it fails unless that build would update itself, and then it
// downloads the zip through the same verified path the updater uses, checks the exe inside has
// the release's own version stamped, so the next check does not offer the same update again.
func TestLiveReleaseChannel(t *testing.T) {
	if os.Getenv("ZX_LIVE_UPDATE_CHECK") != "1" {
		t.Skip("ENV-SKIP: live release check: set ZX_LIVE_UPDATE_CHECK=1")
	}
	oldVer, oldRepo := Version, DefaultRepo
	t.Cleanup(func() { Version, DefaultRepo = oldVer, oldRepo })
	if v := os.Getenv("ZX_LIVE_VERSION"); v != "" {
		Version = v
	}
	DefaultRepo = "essamido52/company-app"
	g := testGW(t)
	g.updateSrcOverride = false // the pinned github.com source, exactly like a real build
	info := g.checkUpdateNet()
	t.Logf("installed %s sees: latest=%q available=%v error=%q zip=%q sum=%q", Version, info.Latest, info.Available, info.Error, info.zipURL, info.sumURL)
	if os.Getenv("ZX_LIVE_EXPECT") != "available" {
		return
	}
	if !info.Available {
		t.Fatalf("an installed %s would NOT update itself: latest stable release is %q, error %q", Version, info.Latest, info.Error)
	}
	zb, err := downloadVerifiedZip(info)
	if err != nil {
		t.Fatalf("verified download: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range zr.File {
		base := f.Name[strings.LastIndex(f.Name, "/")+1:]
		for _, n := range exeEntryNames() {
			if base != n {
				continue
			}
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			found = true
			if !bytes.Contains(b, []byte(info.Latest)) {
				t.Fatalf("%s inside the zip does not carry its own version %q: the app would offer the same update again", f.Name, info.Latest)
			}
			t.Logf("zip ok: sha256 verified, %s (%d bytes) carries version %s", f.Name, len(b), info.Latest)
		}
	}
	if !found {
		t.Fatal("no Zaynox exe inside the zip")
	}
}
