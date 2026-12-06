// The update download is streamed to disk and resumed, because one 5-minute request
// cannot carry a 50 MB bundle over a slow line: native-win-52 died twice (16:37 and
// 16:56) with "context deadline exceeded ... while reading body" and never installed.
// The bytes never sit in memory as a whole, the file is verified from disk, and a cut
// connection continues from where it stopped instead of starting over.

package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Product values; vars so a test can shrink them without touching the product.
var (
	dlTotalBudget         = 60 * time.Minute // the whole download, across every attempt
	dlMaxBytes      int64 = 300 << 20        // the bundle is ~50 MB today; this is the hard stop
	dlAttempts            = 5                // resume attempts before giving up
	dlTempDir             = ""               // "" = os.TempDir()
	dlProgressEvery       = 500 * time.Millisecond
	dlRetrySleep          = 700 * time.Millisecond
)

// downloadToFile fetches the update zip into a temp file, resuming with Range after a
// cut, and returns the path once the sha256 matches. The caller removes the file.
// progress may be nil; it is called with (bytes on disk, total when known, -1 if not).
func downloadToFile(info UpdateInfo, progress func(got, total int64)) (string, error) {
	if strings.TrimSpace(info.zipURL) == "" {
		return "", errors.New("مفيش رابط تنزيل للنسخة دي")
	}
	want, err := fetchUpdateSum(info.sumURL)
	if err != nil {
		return "", err
	}
	dir := dlTempDir
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "zaynox-update-*.zip")
	if err != nil {
		return "", errors.New("مقدرتش أفتح ملف مؤقت للتنزيل: " + err.Error())
	}
	path := f.Name()
	keep := false
	defer func() {
		f.Close()
		if !keep {
			os.Remove(path)
		}
	}()
	deadline := time.Now().Add(dlTotalBudget)
	var have int64
	var lastErr error
	for attempt := 1; attempt <= dlAttempts; attempt++ {
		if !time.Now().Before(deadline) {
			lastErr = errDownloadBudget
			break
		}
		have, lastErr = dlOnce(f, info.zipURL, have, deadline, progress)
		if lastErr == nil {
			break
		}
		if have >= dlMaxBytes {
			break
		}
		time.Sleep(time.Duration(attempt) * dlRetrySleep)
	}
	if lastErr != nil {
		return "", downloadErr(lastErr, have)
	}
	// verify from the file on disk: a resumed download is checked exactly like a clean one
	if err := verifyFileSHA(path, want); err != nil {
		return "", err
	}
	keep = true
	return path, nil
}

var errDownloadBudget = errors.New("التنزيل خد وقت أطول من المسموح")

// downloadErr turns whatever happened into a line the owner can read, with the real
// numbers: how much arrived, why it stopped, and whether the next try continues.
func downloadErr(err error, have int64) error {
	if have >= dlMaxBytes {
		return fmt.Errorf("الملف أكبر من المسموح (%d ميجا)، التنزيل اتوقف والنسخة الحالية سليمة", dlMaxBytes>>20)
	}
	if errors.Is(err, errDownloadBudget) || errors.Is(err, context.DeadlineExceeded) ||
		strings.Contains(err.Error(), "deadline") || strings.Contains(err.Error(), "timeout") {
		return fmt.Errorf("التنزيل قطع بعد %s ميجا (الحد %d دقيقة): %v. النسخة الحالية سليمة، والمحاولة الجاية بتكمل من نفس المكان",
			mbText(have), int(dlTotalBudget.Minutes()), err)
	}
	if have > 0 {
		return fmt.Errorf("التنزيل قطع بعد %s ميجا: %v. النسخة الحالية سليمة، والمحاولة الجاية بتكمل من نفس المكان", mbText(have), err)
	}
	return fmt.Errorf("فشل التنزيل: %v", err)
}

func mbText(n int64) string { return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) }

// dlOnce is one HTTP request. It continues from have when the server honours Range, and
// starts clean when the server answers 200 (Range ignored) so the file can never be a
// mix of two builds.
func dlOnce(f *os.File, u string, have int64, deadline time.Time, progress func(int64, int64)) (int64, error) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return have, err
	}
	req.Header.Set("User-Agent", "CompanyApp-updater")
	req.Header.Set("Accept", "application/octet-stream")
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	c := &http.Client{Transport: updTransport} // no overall Timeout: the deadline above is the budget
	resp, err := c.Do(req)
	if err != nil {
		return have, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		if have > 0 { // the server sent the whole file again: throw the partial away
			if err := f.Truncate(0); err != nil {
				return 0, err
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return 0, err
			}
			have = 0
		}
	case 206:
		if _, err := f.Seek(have, io.SeekStart); err != nil {
			return have, err
		}
	case 416: // nothing left to send: the file we have is the whole thing
		return have, nil
	default:
		return have, fmt.Errorf("السيرفر رد بـ %d", resp.StatusCode)
	}
	total := int64(-1)
	if resp.ContentLength > 0 {
		total = resp.ContentLength + have
	}
	report := func() {
		if progress != nil {
			progress(have, total)
		}
	}
	report()
	buf := make([]byte, 64<<10)
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if have+int64(n) > dlMaxBytes {
				return have, errors.New("الملف أكبر من المسموح")
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return have, werr
			}
			have += int64(n)
			if time.Since(last) >= dlProgressEvery {
				last = time.Now()
				report()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return have, rerr
		}
	}
	if err := f.Sync(); err != nil {
		return have, err
	}
	report()
	if total > 0 && have != total {
		return have, fmt.Errorf("التنزيل وقف عند %d من %d بايت", have, total)
	}
	return have, nil
}

// fetchUpdateSum reads the .sha256 asset and returns the lowercase hex digest.
func fetchUpdateSum(sumURL string) (string, error) {
	sumRaw, err := httpGetTimeout(sumURL, 1<<16, time.Minute)
	if err != nil {
		return "", fmt.Errorf("ملف البصمة مش متاح: %v", err)
	}
	fields := strings.Fields(string(sumRaw))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("ملف الـ sha256 مش سليم")
	}
	return strings.ToLower(fields[0]), nil
}

// verifyFileSHA hashes the file on disk in chunks and compares it with the published digest.
func verifyFileSHA(path, want string) error {
	got, err := fileSHA(path)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("البصمة (sha256) مش مطابقة، التحديث اتلغى والنسخة الحالية سليمة")
	}
	return nil
}

// downloadToFile is the gateway form: the download reports its progress into the state
// the settings card reads.
func (g *Gateway) downloadToFile(info UpdateInfo) (string, error) {
	return downloadToFile(info, g.setDownloadProgress)
}

// setDownloadProgress records how much of the update has arrived, so the card shows
// movement instead of a silent "downloading".
func (g *Gateway) setDownloadProgress(got, total int64) {
	g.mu.Lock()
	g.dlGot, g.dlTotal = got, total
	g.mu.Unlock()
}

// fileSHA is the sha256 of a file on disk, lowercase hex.
func fileSHA(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// firstN cuts a string for a message without running off the end.
func firstN(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// copyFileTo copies src to dst (used to keep the verified zip next to the install when
// staging fails, so a manual finish needs no second download).
func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
