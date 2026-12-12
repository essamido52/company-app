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
