package app

// Project-folders-only access (requirement A20).
//
// Every place that turns a path given by a user, a request or a model into a file
// on disk goes through confinePath (relative input under a root) or confineAbs
// (absolute input that must already be under a root). Both refuse the same
// escapes on every OS, so a Linux test proves the rules a Windows run depends on:
//
//   - absolute paths, a leading slash or backslash, UNC (\\host\share, \\?\C:\x)
//   - any ":" (drive letters, drive-relative "C:x", NTFS alternate streams)
//   - ".." in any element, with "/" or "\" as separator on every OS
//   - Windows device names (CON, NUL, COM1...) and elements Windows would rewrite
//     (trailing dots or spaces)
//   - a symlink anywhere on the path that lands outside the root, and a Windows
//     junction or other reparse point (Go reports those as irregular, and does not
//     follow them, so they are refused rather than trusted)
//
// 8.3 short names need no special rule: a short name is just an element under the
// root, and the real-path comparison sees the long name.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errOutsideRoot = errors.New("مسار خارج المشروع")

var winDeviceNames = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// confineRel validates a relative path lexically and returns it cleaned, with "/" separators.
func confineRel(rel string) (string, error) {
	if rel == "" || strings.ContainsAny(rel, "\x00\r\n") {
		return "", errOutsideRoot
	}
	n := strings.ReplaceAll(rel, `\`, "/")
	if strings.HasPrefix(n, "/") || strings.Contains(n, ":") || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", errOutsideRoot
	}
	var parts []string
	for _, el := range strings.Split(n, "/") {
		switch el {
		case "", ".":
			continue
		case "..":
			return "", errOutsideRoot
		}
		if strings.HasSuffix(el, ".") || strings.HasSuffix(el, " ") {
			return "", errOutsideRoot
		}
		stem := strings.ToLower(el)
		if i := strings.IndexByte(stem, '.'); i >= 0 {
			stem = stem[:i]
		}
		if winDeviceNames[stem] {
			return "", errOutsideRoot
		}
		parts = append(parts, el)
	}
	if len(parts) == 0 {
		return "", errOutsideRoot
	}
	return strings.Join(parts, "/"), nil
}

// confinePath joins rel under root and refuses anything that leaves it.
func confinePath(root, rel string) (string, error) {
	clean, err := confineRel(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	if err := linksStayInside(root, full); err != nil {
		return "", err
	}
	return full, nil
}

// confineAbs checks an absolute path that must live under root (after resolving links).
func confineAbs(root, abs string) (string, error) {
	if strings.ContainsAny(abs, "\x00\r\n") {
		return "", errOutsideRoot
	}
	abs = filepath.Clean(abs)
	r, err := filepath.Rel(filepath.Clean(root), abs)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		// maybe it only looks outside because of a link in root itself (macOS /var, 8.3 names)
		if rr, e := filepath.EvalSymlinks(root); e == nil {
			if ra, e2 := filepath.EvalSymlinks(abs); e2 == nil {
				r2, e3 := filepath.Rel(rr, ra)
				if e3 == nil && r2 != ".." && !strings.HasPrefix(r2, ".."+string(filepath.Separator)) && !filepath.IsAbs(r2) {
					return ra, linksStayInside(root, ra)
				}
			}
		}
		return "", errOutsideRoot
	}
	if err := linksStayInside(root, abs); err != nil {
		return "", err
	}
	return abs, nil
}

// linksStayInside walks every existing element between root and full. A symlink must
// resolve to somewhere under the real root; a junction or other reparse point (which
// Go does not follow) is refused. Missing tail elements are fine: they are created
// under the last element that exists.
func linksStayInside(root, full string) error {
	rootReal := filepath.Clean(root)
	if r, err := filepath.EvalSymlinks(root); err == nil {
		rootReal = r
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(full))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errOutsideRoot
	}
	cur := filepath.Clean(root)
	if rel == "." {
		return nil
	}
	for _, el := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, el)
		fi, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil // nothing below this exists yet
			}
			return errOutsideRoot
		}
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return errOutsideRoot // broken or looping link: target unknown
			}
			r, err := filepath.Rel(rootReal, real)
			if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
				return errOutsideRoot
			}
		case fi.Mode()&os.ModeIrregular != 0:
			return errOutsideRoot // Windows junction / reparse point
		}
	}
	return nil
}

// scLinkType reports a symlink, or a Windows junction or other reparse point (which Go
// reports as irregular and does not follow). Project walkers skip these, so a link
// inside a project can never pull a file from outside it into a read, a copy, an
// export or a pack.
func scLinkType(m os.FileMode) bool { return m&(os.ModeSymlink|os.ModeIrregular) != 0 }
