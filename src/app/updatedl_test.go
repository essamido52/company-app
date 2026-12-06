// The update download has to survive the owner's line. native-win-52 died twice (16:37 and
// 16:56) with "context deadline exceeded ... while reading body" on a 50 MB bundle, because
// one request had a 5-minute total budget and the whole zip was read into memory. These
// tests hold the fix: stream to disk, resume with Range, verify from disk, and say the real
// reason when something stops it.

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// dlBody makes a body of n bytes and its published digest.
func dlBody(n int) ([]byte, string) {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + 13)
	}
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:])
}

// dlSrv serves /x.zip (through zip, when given) and /x.zip.sha256.
func dlSrv(t *testing.T, body []byte, sum string, zip http.HandlerFunc) UpdateInfo {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/x.zip.sha256", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  x.zip\n", sum)
	})
	if zip == nil {
		zip = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Write(body)
		}
	}
	mux.HandleFunc("/x.zip", zip)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return UpdateInfo{zipURL: s.URL + "/x.zip", sumURL: s.URL + "/x.zip.sha256"}
}

// A slow but steady line must finish: about 40 KB/s, far under the ~170 KB/s the old
// 5-minute request needed for the 50 MB bundle.
func TestASlowDownloadStillFinishes(t *testing.T) {
	body, sum := dlBody(1 << 20)
	info := dlSrv(t, body, sum, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		fl := w.(http.Flusher)
		const chunk = 25 << 10
		for i := 0; i < len(body); i += chunk {
			end := i + chunk
			if end > len(body) {
				end = len(body)
			}
			if _, err := w.Write(body[i:end]); err != nil {
				return
			}
			fl.Flush()
			time.Sleep(25 * time.Millisecond)
		}
	})
	var lastGot, lastTotal int64
	path, err := downloadToFile(info, func(g, tt int64) { lastGot, lastTotal = g, tt })
	if err != nil {
		t.Fatalf("a slow but steady download must finish: %v", err)
	}
	defer os.Remove(path)
	if err := verifyFileSHA(path, sum); err != nil {
		t.Fatalf("the finished file must match the published sha256: %v", err)
	}
	if lastGot != int64(len(body)) || lastTotal != int64(len(body)) {
		t.Fatalf("the card needs the real numbers: got %d of %d, want %d of %d", lastGot, lastTotal, len(body), len(body))
	}
}

// A cut connection must continue from where it stopped, not start over.
func TestACutDownloadResumesWithRange(t *testing.T) {
	old := dlRetrySleep
	dlRetrySleep = 10 * time.Millisecond
	defer func() { dlRetrySleep = old }()
	body, sum := dlBody(400 << 10)
	cut := 150 << 10
	var mu sync.Mutex
	var ranges []string
	info := dlSrv(t, body, sum, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		n := len(ranges)
		mu.Unlock()
		start := 0
		if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") {
			if i, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-")); err == nil {
				start = i
			}
		}
		if n == 1 {
			// send the first slice, then drop the connection the way a real cut does
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Write(body[:cut])
			w.(http.Flusher).Flush()
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
				}
			}
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
		w.Header().Set("Content-Length", strconv.Itoa(len(body)-start))
		w.WriteHeader(206)
		w.Write(body[start:])
	})
	path, err := downloadToFile(info, nil)
	if err != nil {
		t.Fatalf("a cut download must resume and finish: %v", err)
	}
	defer os.Remove(path)
	mu.Lock()
	n, rgs := len(ranges), append([]string(nil), ranges...)
	mu.Unlock()
	if n < 2 {
		t.Fatalf("the download must retry after a cut, got %d request(s)", n)
	}
	if rgs[1] == "" {
		t.Fatalf("the second request must ask for the rest with Range, got %q", rgs[1])
	}
	if err := verifyFileSHA(path, sum); err != nil {
		t.Fatalf("a resumed file must still match the published sha256: %v", err)
	}
}

// A wrong digest stops the update and says so in words the owner can read.
func TestAWrongSHAStopsTheUpdateWithAReadableReason(t *testing.T) {
	body, _ := dlBody(64 << 10)
	_, other := dlBody(1) // a digest that belongs to something else
	info := dlSrv(t, body, other, nil)
	_, err := downloadToFile(info, nil)
	if err == nil {
		t.Fatal("a wrong sha256 must stop the update")
	}
	if !strings.Contains(err.Error(), "البصمة") {
		t.Fatalf("the reason must name the fingerprint check: %v", err)
	}
	if strings.Contains(err.Error(), "التنزيل قطع") {
		t.Fatalf("a wrong hash must not be reported as a network cut: %v", err)
	}
}

// The size cap stops a runaway download with a clear reason.
func TestAnOversizedFileStopsAtTheCap(t *testing.T) {
	oldMax, oldSleep := dlMaxBytes, dlRetrySleep
	dlMaxBytes, dlRetrySleep = 32<<10, 10*time.Millisecond
	defer func() { dlMaxBytes, dlRetrySleep = oldMax, oldSleep }()
	body, sum := dlBody(256 << 10)
	info := dlSrv(t, body, sum, nil)
	_, err := downloadToFile(info, nil)
	if err == nil || !strings.Contains(err.Error(), "أكبر من المسموح") {
		t.Fatalf("a file over the cap must stop with the size reason, got %v", err)
	}
}

// The agreed numbers: 60 minutes, 300 MB, 5 attempts, and a feed budget longer than one
// API check. A silent shrink of any of these is what broke win-52.
func TestTheDownloadBudgetIsTheOneWeAgreed(t *testing.T) {
	if dlTotalBudget < 60*time.Minute {
		t.Fatalf("the download budget must be at least 60 minutes, it is %v", dlTotalBudget)
	}
	if dlMaxBytes < 300<<20 {
		t.Fatalf("the size cap must be at least 300 MB, it is %d", dlMaxBytes)
	}
	if dlAttempts < 5 {
		t.Fatalf("the download must try at least 5 times, it tries %d", dlAttempts)
	}
	if updFeedTimeout < 60*time.Second {
		t.Fatalf("the atom feed budget must be at least 60 seconds, it is %v", updFeedTimeout)
	}
	if updFeedTimeout <= updCheckTimeout {
		t.Fatalf("the free feed must get more time (%v) than one API check (%v)", updFeedTimeout, updCheckTimeout)
	}
}

// The gateway keeps the numbers the settings card shows, so the owner sees movement
// instead of a silent "downloading".
func TestTheCardSeesTheDownloadMoving(t *testing.T) {
	g := testGW(t)
	body, sum := dlBody(128 << 10)
	info := dlSrv(t, body, sum, nil)
	path, err := g.downloadToFile(info)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	g.mu.Lock()
	got, total := g.dlGot, g.dlTotal
	g.mu.Unlock()
	if got != int64(len(body)) || total != int64(len(body)) {
		t.Fatalf("the card must read %d of %d, it reads %d of %d", len(body), len(body), got, total)
	}
	if mbText(got) != "0.1" {
		t.Fatalf("the megabytes must be shown as a short number, got %q", mbText(got))
	}
}

// The card payload carries the numbers, and says them in megabytes the owner can read.
func TestTheApplyPayloadCarriesTheProgress(t *testing.T) {
	m := applyPayload("", "بينزّل", 20<<20, 50<<20)
	if m["dl_got"] != strconv.Itoa(20<<20) || m["dl_total"] != strconv.Itoa(50<<20) {
		t.Fatalf("the payload must carry the byte numbers: %v", m)
	}
	if m["dl_pct"] != "40" {
		t.Fatalf("20 of 50 MB is 40%%, the payload says %q", m["dl_pct"])
	}
	if !strings.Contains(m["dl"], "20.0") || !strings.Contains(m["dl"], "50.0") || !strings.Contains(m["dl"], "40%") {
		t.Fatalf("the line must show megabytes and the percentage: %q", m["dl"])
	}
	// before the server says how big the file is, show what arrived and no invented total
	m = applyPayload("", "", 3<<20, -1)
	if m["dl_total"] != "" || m["dl_pct"] != "" {
		t.Fatalf("an unknown total must not become a fake percentage: %v", m)
	}
	if !strings.Contains(m["dl"], "3.0") {
		t.Fatalf("the arrived megabytes must still show: %q", m["dl"])
	}
	// nothing downloaded yet: no line at all, never "0 of 0"
	if m := applyPayload("", "", 0, 0); m["dl"] != "" {
		t.Fatalf("no download means no line: %v", m)
	}
}
