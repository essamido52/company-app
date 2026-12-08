package app

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
)

// Compact storage: old logs and backups are compressed with zstd (lossless).
// A file is replaced by its .zst only after it was decompressed again and matched byte for byte.

const zstExt = ".zst"

// maxPackBytes is the largest file compacted in place. Packing reads a file, compresses it,
// decompresses it again and compares hashes, so a bigger file would need several hundred MB of
// RAM and can exceed the decoder's own memory cap: the check then fails after the whole file was
// compressed for nothing, and the button looks dead. Files above this are skipped before anything
// is read, and the count goes to the window.
const maxPackBytes = 200 << 20

// ErrTooBigToPack: the file is bigger than maxPackBytes, so it is left exactly as it is.
var ErrTooBigToPack = errors.New("الملف أكبر من الحد اللي نقدر نضغطه ونتحقق منه")

var (
	zenc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	zdec, _ = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(maxPackBytes+(64<<20)))
)

// extensions that are already compressed or opaque: no gain, never touched.
var incompressible = map[string]bool{".zst": true, ".zip": true, ".gz": true, ".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".mp4": true, ".exe": true, ".enc": true, ".key": true, ".db": true, ".sqlite": true}

func Compress(b []byte) []byte { return zenc.EncodeAll(b, nil) }

func Decompress(b []byte) ([]byte, error) { return zdec.DecodeAll(b, nil) }

// PackFile compresses one file in place (name -> name.zst) and verifies before deleting the original.
// Returns original and packed sizes. Skips files that are already packed or incompressible.
func PackFile(path string) (orig, packed int64, err error) {
	if incompressible[strings.ToLower(filepath.Ext(path))] {
		return 0, 0, nil
	}
	if fi, e := os.Stat(path); e == nil && fi.Size() > maxPackBytes {
		return 0, 0, ErrTooBigToPack
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	c := Compress(b)
	back, err := Decompress(c)
	if err != nil || sha256.Sum256(back) != sha256.Sum256(b) {
		return 0, 0, errors.New("التحقق من الضغط فشل، الملف الأصلي اتساب زي ما هو")
	}
	if len(c) >= len(b) {
		return 0, 0, nil // no gain
	}
	tmp := path + zstExt + ".tmp"
	if err := os.WriteFile(tmp, c, 0o644); err != nil {
		return 0, 0, err
	}
	if err := os.Rename(tmp, path+zstExt); err != nil {
		return 0, 0, err
	}
	if err := os.Remove(path); err != nil {
		return 0, 0, err
	}
	return int64(len(b)), int64(len(c)), nil
}

// ReadReadable returns a file as text. .zst files are decompressed. Binary data is refused.
func ReadReadable(path string, max int64) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if strings.HasSuffix(path, zstExt) {
		if b, err = Decompress(b); err != nil {
			return "", errors.New("الملف تالف أو مش مضغوط صح")
		}
	}
	if int64(len(b)) > max {
		b = b[:max]
		for len(b) > 0 && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", errors.New("الملف ده مش نص (binary)، مفيش عرض مقروء ليه")
	}
	return string(b), nil
}

// readFileMaybePacked reads path, falling back to path.zst.
func readFileMaybePacked(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		return b, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	c, err2 := os.ReadFile(path + zstExt)
	if err2 != nil {
		return nil, err
	}
	return Decompress(c)
}

type StoreStats struct {
	Files         int    `json:"files"`
	PackedFiles   int    `json:"packed_files"`
	PlainBytes    int64  `json:"plain_bytes"`
	PackedBytes   int64  `json:"packed_bytes"`
	OriginalOfAll int64  `json:"original_size_of_packed"`
	SavedBytes    int64  `json:"saved_bytes"`
	Note          string `json:"note"`
}

// StorageRoots are the only folders the packer and the viewer may touch.
func (g *Gateway) storageRoots() []string {
	return []string{g.P.Logs(), filepath.Join(g.P.Data(), "backups"), filepath.Join(g.P.Data(), "archive"), filepath.Join(g.P.Root, "projects")}
}

func (g *Gateway) allowedPath(rel string) (string, error) {
	for _, r := range g.storageRoots() {
		full := filepath.Join(g.P.Root, filepath.FromSlash(rel))
		if !strings.HasPrefix(full, filepath.Clean(g.P.Root)+string(filepath.Separator)) {
			return "", errors.New("مسار غير مسموح")
		}
		if full == r || strings.HasPrefix(full, r+string(filepath.Separator)) {
			if _, err := confinePath(g.P.Root, rel); err != nil { // drive/UNC/ADS, links and junctions
				return "", errors.New("مسار غير مسموح")
			}
			return full, nil
		}
	}
	return "", errors.New("المسار ده برا الفولدرات المسموحة")
}

func (g *Gateway) StorageStats() StoreStats {
	var s StoreStats
	for _, r := range g.storageRoots() {
		filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
				return nil
			}
			if err != nil || d.IsDir() {
				return nil
			}
			fi, e := d.Info()
			if e != nil {
				return nil
			}
			s.Files++
			if strings.HasSuffix(p, zstExt) {
				s.PackedFiles++
				s.PackedBytes += fi.Size()
				if c, e := os.ReadFile(p); e == nil {
					var h zstd.Header
					if h.Decode(c) == nil && h.HasFCS {
						s.OriginalOfAll += int64(h.FrameContentSize)
					}
				}
			} else {
				s.PlainBytes += fi.Size()
			}
			return nil
		})
	}
	s.SavedBytes = s.OriginalOfAll - s.PackedBytes
	s.Note = "الضغط بدون فقد: النص (لوجات، JSON، كود) عادة بيصغر ٤ لـ ١٠ مرات. الصور والـ zip والـ exe مفيهاش توفير وبنسيبها."
	return s
}

// PackOld compresses logs and backups older than minAge. Today's log stays plain because it is still being written.
// PackReport is what one compaction pass did, and it is what the window shows.
type PackReport struct {
	Files        int      `json:"packed_files"`
	Orig         int64    `json:"original_bytes"`
	Packed       int64    `json:"packed_bytes"`
	Skipped      int      `json:"skipped_files"`
	SkippedBytes int64    `json:"skipped_bytes"`
	MaxFileBytes int64    `json:"max_file_bytes"`
	Errors       []string `json:"errors"`
}

func (g *Gateway) PackOld(minAge time.Duration) PackReport {
	rep := PackReport{MaxFileBytes: maxPackBytes, Errors: []string{}}
	for _, r := range []string{g.P.Logs(), filepath.Join(g.P.Data(), "backups")} {
		filepath.WalkDir(r, func(p string, d fs.DirEntry, err error) error {
			if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
				return nil
			}
			if err != nil || d.IsDir() || strings.HasSuffix(p, zstExt) {
				return nil
			}
			fi, e := d.Info()
			if e != nil || time.Since(fi.ModTime()) < minAge {
				return nil
			}
			o, c, e := PackFile(p)
			if e == ErrTooBigToPack {
				rep.Skipped++
				if fi, se := d.Info(); se == nil {
					rep.SkippedBytes += fi.Size()
				}
				return nil
			}
			if e != nil {
				rep.Errors = append(rep.Errors, filepath.Base(p)+": "+e.Error())
				return nil
			}
			if o > 0 {
				rep.Files++
				rep.Orig += o
				rep.Packed += c
			}
			return nil
		})
	}
	return rep
}

func (g *Gateway) handleStoreStats(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, g.StorageStats())
}

func (g *Gateway) handleStorePack(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	jsonOut(w, g.PackOld(time.Hour))
}

func (g *Gateway) handleStoreList(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		Packed bool   `json:"packed"`
		Time   string `json:"time"`
	}
	var out []item
	for _, root := range g.storageRoots() {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
				return nil
			}
			if err != nil || d.IsDir() || len(out) > 500 {
				return nil
			}
			if strings.Contains(p, string(filepath.Separator)+".git"+string(filepath.Separator)) {
				return nil
			}
			fi, e := d.Info()
			if e != nil {
				return nil
			}
			rel, _ := filepath.Rel(g.P.Root, p)
			out = append(out, item{filepath.ToSlash(rel), fi.Size(), strings.HasSuffix(p, zstExt), fi.ModTime().Format("2006-01-02 15:04")})
			return nil
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	jsonOut(w, out)
}

// handleStoreView turns a stored (possibly compressed) file back into readable text.
func (g *Gateway) handleStoreView(w http.ResponseWriter, r *http.Request) {
	full, err := g.allowedPath(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	txt, err := ReadReadable(full, 2<<20)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, txt)
}

// handleStoreExport writes a readable copy of every packed file into data/readable-export.
func (g *Gateway) handleStoreExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	dst := filepath.Join(g.P.Data(), "readable-export")
	n := 0
	for _, root := range g.storageRoots()[:3] {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
				return nil
			}
			if err != nil || d.IsDir() || !strings.HasSuffix(p, zstExt) {
				return nil
			}
			c, e := os.ReadFile(p)
			if e != nil {
				return nil
			}
			b, e := Decompress(c)
			if e != nil {
				return nil
			}
			rel, _ := filepath.Rel(g.P.Root, strings.TrimSuffix(p, zstExt))
			out := filepath.Join(dst, rel)
			os.MkdirAll(filepath.Dir(out), 0o755)
			if os.WriteFile(out, b, 0o644) == nil {
				n++
			}
			return nil
		})
	}
	jsonOut(w, map[string]any{"exported": n, "folder": dst})
}
