package app

import (
	"os"
	"path/filepath"
	"strings"
)

// 179: الكود مش لازم يكون في جذر المشروع. الخطة ممكن تحط المشروع في مجلد فرعي
// (healthservice/go.mod)، والبرنامج كان بيدور على go.mod في الجذر بس، فمفيش بناء
// ولا تستات اتشغلوا على الكود اللي اتكتب فعلًا.

// buildRoot is the folder a build or a test can run in: the project root when it has a
// project file, otherwise the shallowest sub-folder that has one.
func buildRoot(dir string) string {
	if kindOfDir(dir) != "" {
		return dir
	}
	best, bestDepth := "", 1<<30
	root := dir
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr == nil && rel != "." {
				if depth := len(strings.Split(filepath.ToSlash(rel), "/")); depth > 4 {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if kind := kindOfFile(d.Name()); kind != "" {
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			depth := len(strings.Split(filepath.ToSlash(rel), "/"))
			if depth < bestDepth {
				best, bestDepth = filepath.Dir(p), depth
			}
		}
		return nil
	})
	if best == "" {
		return dir
	}
	return best
}

// kindOfFile maps a project file name to the kind of build it asks for.
func kindOfFile(name string) string {
	switch strings.ToLower(name) {
	case "go.mod":
		return "go"
	case "package.json":
		return "js"
	case "pyproject.toml", "setup.py":
		return "python"
	}
	return ""
}

// kindOfDir reports the build kind of one folder, if any.
func kindOfDir(dir string) string {
	for _, n := range []string{"go.mod", "package.json", "pyproject.toml", "setup.py"} {
		if hasFile(dir, n) {
			return kindOfFile(n)
		}
	}
	return ""
}

// collapseBase removes a repeated build-folder name: healthservice/healthservice/x.go
// becomes healthservice/x.go. 184: the path was being prefixed on every attempt.
func collapseBase(p, base string) string {
	if base == "" || base == "." {
		return p
	}
	segs := strings.Split(p, "/")
	out := make([]string, 0, len(segs))
	for _, s := range segs {
		if len(out) > 0 && s == base && out[len(out)-1] == base {
			continue
		}
		out = append(out, s)
	}
	return strings.Join(out, "/")
}

// writeTarget resolves one written path against the build folder exactly once:
// a path that already starts with the build folder keeps it, and a bare name gets it
// added once. It returns the absolute path, the project-relative path (the key the
// conflict guard and the backups use) and the path relative to the build folder (gofmt).
func writeTarget(projDir, bdir, p string) (full, relProj, relBuild string, err error) {
	p = strings.TrimLeft(filepath.ToSlash(strings.TrimSpace(p)), "/")
	base := filepath.Base(bdir)
	p = collapseBase(p, base)
	if bdir == projDir {
		relProj, relBuild = p, p
	} else if p == base || strings.HasPrefix(p, base+"/") {
		relProj, relBuild = p, strings.TrimPrefix(p, base+"/")
	} else {
		relProj, relBuild = base+"/"+p, p
	}
	full, err = safeJoin(projDir, relProj)
	if err != nil {
		return "", "", "", err
	}
	if want, jerr := safeJoin(bdir, relBuild); jerr == nil && filepath.Clean(want) != filepath.Clean(full) {
		return "", "", "", os.ErrInvalid
	}
	return full, relProj, relBuild, nil
}
