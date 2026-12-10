package app

// One place that answers the two questions every path-taking route has to ask:
// may this path be read, and may something be written here.
//
// The routes used to answer for themselves, and they disagreed: /api/doctext
// refused a link into ~/.ssh while /api/search/files read the same link, and the
// drive backup wrote its zip inside the projects tree and inside data/.
// Both answers resolve links first, so a link is judged by where it lands.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// keyDirParts are the folders that hold credentials. They stay closed even
// inside a root the owner allowed: a root is about work, not about keys.
var keyDirParts = []string{
	"/.ssh/", "/.aws/", "/.gnupg/", "/.docker/", "/.kube/", "/.config/gh/",
	"/.config/gcloud/", "/.password-store/", "/.azure/",
}

// pathInKeyDir reports whether p sits inside a credentials folder.
func pathInKeyDir(p string) bool {
	low := filepath.ToSlash(p)
	if !strings.HasPrefix(low, "/") && !strings.Contains(low, ":") {
		low = "/" + low
	}
	if !strings.HasSuffix(low, "/") {
		low += "/"
	}
	low = strings.ToLower(low)
	for _, bad := range keyDirParts {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
}

// pathReadable returns the real path to read, or why it is refused. It is the
// one reader guard: keys folders, the app's own data folder, secret-looking
// names and anything outside the access roots are refused.
func (g *Gateway) pathReadable(p string) (string, error) {
	real, err := g.docTextPathAllowed(p)
	if err != nil {
		return "", err
	}
	if pathInKeyDir(real) {
		return "", errors.New("المسار ده جوه مجلد مفاتيح، مش هقراه")
	}
	return real, nil
}

// pathWritable returns the real folder to write in, or why it is refused: the
// projects tree (a backup inside the tree it backs up), the app's own data and
// config folders, and credentials folders.
func (g *Gateway) pathWritable(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("اكتب مسار الفولدر")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", errors.New("مسار مش مفهوم")
	}
	abs = filepath.Clean(abs)
	if pathHasDotDot(abs) {
		return "", errors.New("المسار غير سليم")
	}
	real := abs
	if r, e := filepath.EvalSymlinks(abs); e == nil {
		real = filepath.Clean(r)
	} else if fi, lerr := os.Lstat(abs); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("المسار ده رابط مش قادر أوصل لهدفه")
	}
	if pathInKeyDir(real) {
		return "", errors.New("المسار ده جوه مجلد مفاتيح، مش هكتب فيه")
	}
	if resolveInside(real, filepath.Join(g.P.Root, "projects")) {
		return "", errors.New("المسار جوه المشاريع. اختار فولدر بره شجرة المشاريع.")
	}
	if resolveInside(real, g.P.Data()) {
		return "", errors.New("فولدر بيانات البرنامج مقفول. اختار مسار بره مجلد البرنامج.")
	}
	if resolveInside(real, g.P.Config()) {
		return "", errors.New("فولدر إعدادات البرنامج مقفول. اختار مسار بره مجلد البرنامج.")
	}
	if resolveInside(real, g.P.Root) {
		return "", errors.New("المسار جوه مجلد البرنامج. اختار مسار بره مجلد البرنامج.")
	}
	return real, nil
}
