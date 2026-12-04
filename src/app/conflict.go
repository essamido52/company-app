package app

// File conflict check: before the engine writes a file it must be sure nobody
// else changed that file since this work item started. The model plans against
// what it read; if the owner (or another program) edited the file in between,
// writing would silently destroy that edit. So each work item takes a cheap
// snapshot of the project files, and every write is compared against it.
//
// Nothing is sent anywhere and no extra file is created: the snapshot lives in
// memory for the length of one work item.

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	conflictMaxFiles = 5000
	conflictMaxBytes = 1 << 20 // files above 1 MiB are not hashed, only sized
)

// conflictSnapshot records a fingerprint per project file (relative slash path).
func conflictSnapshot(dir string) map[string]string {
	base := map[string]string{}
	n := 0
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		n++
		if n > conflictMaxFiles {
			return filepath.SkipAll
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil {
			return nil
		}
		base[filepath.ToSlash(rel)] = fileFingerprint(path)
		return nil
	})
	return base
}

// fileFingerprint is size + hash for normal files, and just size for big ones.
func fileFingerprint(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if st.Size() > conflictMaxBytes {
		return "size:" + itoa64(st.Size()) + ":" + st.ModTime().UTC().Format("20060102150405")
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// conflictCheck reports whether writing relPath would overwrite a change made
// outside this run. A file that did not exist at snapshot time but exists now
// counts as changed too: somebody else created it while the model was working.
func conflictCheck(base map[string]string, dir, relPath string) (bool, string) {
	rel := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(relPath), string(filepath.Separator)))
	full, cerr := confinePath(dir, relPath)
	if cerr != nil { // never fingerprint (read) a file outside the project
		return true, "المسار " + rel + " خارج المشروع. مش هكتب فيه."
	}
	now := fileFingerprint(full)
	if now == "" { // nothing on disk: safe to create
		return false, ""
	}
	was, known := base[rel]
	if !known {
		return true, "الملف " + rel + " اتعمل من بره بعد ما بدأنا الشغل عليه. مش هكتب فوقه من غير ما تراجعه."
	}
	if was != now {
		return true, "الملف " + rel + " اتغير من بره بعد ما بدأنا الشغل عليه. مش هكتب فوقه من غير ما تراجعه."
	}
	return false, ""
}
