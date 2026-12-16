package app

// The scorecard used to report the endpoint count as a floor, because the router
// cannot list what was registered directly on the mux. When the source tree sits
// next to the running binary we can do better: read the Go files and count every
// route registration we find, so the number is the real one instead of a minimum.
// When the source is not there, the old honest label stays.

import (
	_ "embed"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// routesManifest is the list of routes this build registers, generated from the
// source and carried inside the binary. A released build ships without the
// source, so this is what makes the endpoint count real there instead of a floor.
// A test regenerates it from the source and fails when the two drift apart.
//
//go:embed routes_manifest.txt
var routesManifest string

// endpointScan is what the source scan found.
type endpointScan struct {
	Found bool     `json:"found"`
	Root  string   `json:"root,omitempty"`
	Files int      `json:"files"`
	Paths []string `json:"paths,omitempty"`
	Note  string   `json:"note"`
}

// endpointRouteRe matches the three ways this program registers a route: through
// regAPI, and directly through mux.HandleFunc or mux.Handle.
var endpointRouteRe = regexp.MustCompile(`(?:regAPI\(mux,\s*|mux\.HandleFunc\(\s*|mux\.Handle\(\s*)"(/[^"]*)"`)

// sourceDirsNear lists the places the source may sit relative to the binary, in
// the order they are tried.
func sourceDirsNear(exe string) []string {
	dir := filepath.Dir(exe)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return []string{
		filepath.Join(dir, "src"),
		filepath.Join(dir, "..", "src"),
		dir,
		filepath.Join(dir, ".."),
	}
}

// scanEndpoints counts the routes registered in the source tree that sits next to
// the binary. It reads only .go files, never follows a huge tree, and gives up
// quietly when there is no source to read.
func scanEndpoints(exe string) endpointScan {
	dirs := sourceDirsNear(exe)
	if env := strings.TrimSpace(os.Getenv("COMPANYAPP_SOURCE")); env != "" {
		dirs = append([]string{env}, dirs...)
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		paths, files, ok := scanRoutesIn(d)
		if !ok {
			continue
		}
		return endpointScan{Found: true, Root: d, Files: files, Paths: paths,
			Note: "عدد الـendpoints من مسح السورس جنب البرنامج: كل تسجيل route في ملفات Go اتعد، مش حد أدنى."}
	}
	return endpointScan{Found: false, Note: "السورس مش جنب البرنامج، فالعدد حد أدنى من الـroutes المسجلة عن طريق regAPI بس."}
}

// scanRoutesIn walks one directory tree for Go files and collects the route paths.
// It stops after maxFiles so a wrong guess at the root cannot walk the machine.
func scanRoutesIn(root string) ([]string, int, bool) {
	const maxFiles = 4000
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil, 0, false
	}
	seen := map[string]bool{}
	files := 0
	base := strings.Count(filepath.Clean(root), string(filepath.Separator))
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
			return nil
		}
		if err != nil {
			return nil
		}
		depth := strings.Count(filepath.Clean(p), string(filepath.Separator)) - base
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "dist" || name == "vendor" {
				return filepath.SkipDir
			}
			if depth >= 4 { // never walk deep into an unknown tree
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		// z259: ملفات القوالب فيها مسارات المشاريع اللي بتتولّد (مش مسارات برنامجنا)،
		// فمابتدخلش في عد الـendpoints.
		if strings.HasPrefix(d.Name(), "templates") {
			return nil
		}
		files++
		if files > maxFiles {
			return filepath.SkipAll
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		for _, m := range endpointRouteRe.FindAllStringSubmatch(string(b), -1) {
			if len(m) > 1 {
				seen[m[1]] = true
			}
		}
		return nil
	})
	if files == 0 || len(seen) == 0 {
		return nil, files, false
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, files, true
}

// endpointCount is what the scorecard shows: the real count when the source was
// readable, and the honest floor label when it was not.
func endpointCount(exe string, registered int) (int, string, string, endpointScan) {
	scan := scanEndpoints(exe)
	if scan.Found {
		return len(scan.Paths), "من مسح السورس", "العدد مقروء من ملفات Go اللي جنب البرنامج (" + itoa(scan.Files) + " ملف).", scan
	}
	// The manifest describes the whole program. A tiny mux (a test, or a stripped
	// build that wired almost nothing) is not that program, so its own count stands.
	if list := manifestRoutes(); len(list) > 0 && registered*2 >= len(list) {
		scan.Found = true
		scan.Paths = list
		scan.Root = "routes_manifest.txt"
		scan.Note = "العدد من قايمة الـroutes المدمجة في البرنامج وقت البناء، فالعدد حقيقي حتى لو السورس مش موجود."
		return len(list), "من قايمة مدمجة", "العدد مقروء من قايمة الـroutes اللي اتبنت مع البرنامج (" + itoa(len(list)) + " مسار)، ودي متولدة من السورس ومتحققة باختبار.", scan
	}
	return registered, scoreUnknown, "عدد الـendpoints المسجلة عن طريق regAPI بس، وده حد أدنى. مفيش سورس ولا قايمة مدمجة فمقدرناش نعد الباقي.", scan
}

// manifestRoutes reads the embedded route list. An empty or missing manifest
// leaves the caller on the honest minimum label.
func manifestRoutes() []string {
	var out []string
	for _, line := range strings.Split(routesManifest, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "/") {
			out = append(out, line)
		}
	}
	return out
}
