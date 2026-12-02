package app

// Failed-start rollback. After an update swaps the exe, the OLD binary (kept as .prev)
// is launched in --watch mode. If the new version does not answer /api/version with the
// expected version in time, the watcher puts the previous exe back and starts it, and
// records the bad version so the updater does not install it again in a loop.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// restartExpect is the version an update just installed; empty for rollbacks and tests.
var restartExpect string

var watchTimeout = 60 * time.Second

// startFn launches an exe detached; replaceable in tests.
var startFn = func(exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "COMPANYAPP_NOBROWSER=1", "COMPANYAPP_RESTARTED=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func prevPath(exe string) string {
	return filepath.Join(filepath.Dir(exe), strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))+".prev"+filepath.Ext(exe))
}

func badVersionPath(dataDir string) string { return filepath.Join(dataDir, "bad-version.txt") }

// runWatch returns true when the new version came up, false when it rolled back.
func runWatch(addr, want, exe, dataDir string, timeout time.Duration) bool {
	restartLogDir = filepath.Join(dataDir, "logs")
	cl := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if resp, err := cl.Get("http://" + addr + "/api/version"); err == nil {
			var v struct {
				Version string `json:"version"`
			}
			json.NewDecoder(resp.Body).Decode(&v)
			resp.Body.Close()
			if v.Version == want {
				restartLog("watchdog: " + want + " is up, no rollback needed")
				return true
			}
		}
		time.Sleep(time.Second)
	}
	restartLog("watchdog: " + want + " never came up, rolling back to the previous version")
	if err := RollbackExe(exe); err != nil {
		restartLog("watchdog: rollback failed: " + err.Error())
		return false
	}
	os.WriteFile(badVersionPath(dataDir), []byte(want), 0o644)
	if err := startFn(exe); err != nil {
		restartLog("watchdog: could not start the previous version: " + err.Error())
	} else {
		restartLog("watchdog: previous version started; " + want + " is blacklisted until a newer one ships")
	}
	return false
}

// spawnWatcher launches the previous exe in watch mode (before the old process exits).
func spawnWatcher(exe string) {
	prev := prevPath(exe)
	if restartExpect == "" {
		return
	}
	if _, err := os.Stat(prev); err != nil {
		return
	}
	root := filepath.Dir(exe)
	if v := os.Getenv("COMPANYAPP_HOME"); v != "" {
		root = v
	}
	cmd := exec.Command(prev, "--watch", listenAddr, restartExpect, exe, filepath.Join(root, "data"))
	cmd.Dir = filepath.Dir(exe)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		restartLog("watchdog could not start: " + err.Error())
		return
	}
	cmd.Process.Release()
	restartLog("watchdog started for " + restartExpect)
}

// watchMain handles `--watch addr want exe dataDir`.
func watchMain(args []string) {
	if len(args) < 4 {
		fmt.Println("usage: --watch addr version exe datadir")
		return
	}
	t := watchTimeout
	if n, err := strconv.Atoi(os.Getenv("COMPANYAPP_WATCH_SECONDS")); err == nil && n > 0 {
		t = time.Duration(n) * time.Second
	}
	runWatch(args[0], args[1], args[2], args[3], t)
}

// isBadVersion reports whether this version was rolled back before.
func (g *Gateway) isBadVersion(v string) bool {
	b, err := os.ReadFile(badVersionPath(g.P.Data()))
	return err == nil && strings.TrimSpace(string(b)) == v && v != ""
}
