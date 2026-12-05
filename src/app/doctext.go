package app

// Stream G3: turn an uploaded document into plain text for the model.
// markitdown-inspired, but native: docx, xlsx and pptx are zip files with XML
// inside, so the standard library is enough. PDF needs a real parser and is not
// supported here (it says so plainly instead of guessing).

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const docTextMaxBytes = 8 << 20

// docTextKind names the converter that will be used for a file name.
func docTextKind(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".docx":
		return "docx"
	case ".xlsx":
		return "xlsx"
	case ".pptx":
		return "pptx"
	case ".pdf":
		return "pdf"
	case ".txt", ".md", ".json", ".go", ".py", ".js", ".csv", ".html", ".xml", ".yaml", ".yml":
		return "text"
	}
	return ""
}

// docTextSupported lists what the converter can read, for the UI hint.
func docTextSupported() []string { return []string{"docx", "xlsx", "pptx", "pdf", "text"} }

// docTextFromFile returns the plain text of a supported document.
func docTextFromFile(path string) (string, string, error) {
	kind := docTextKind(path)
	if kind == "" {
		return "", "", errors.New("نوع الملف ده مش مدعوم. المدعوم: docx و xlsx و pptx والملفات النصية")
	}
	if kind == "pdf" {
		text, err := pdfTextFromFile(path)
		return text, kind, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", kind, errors.New("الملف مش موجود")
	}
	if fi.Size() > docTextMaxBytes {
		return "", kind, errors.New("الملف كبير أكتر من 8 ميجا، قسّمه الأول")
	}
	if kind == "text" {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", kind, errors.New("مقدرناش نقرا الملف")
		}
		return string(b), kind, nil
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", kind, errors.New("الملف تالف أو مش ملف Office سليم")
	}
	defer zr.Close()
	switch kind {
	case "docx":
		return docxText(zr), kind, nil
	case "xlsx":
		return xlsxText(zr), kind, nil
	case "pptx":
		return pptxText(zr), kind, nil
	}
	return "", kind, nil
}

// zipFileText reads one member as text, capped.
func zipFileText(zr *zip.ReadCloser, name string) string {
	// Same class as the repopack separator bug: a zip built on Windows can carry backslashes
	// in its entry names, and an exact match then finds nothing and the document reads as
	// empty. Compare with one spelling on both sides.
	want := strings.ReplaceAll(name, "\\", "/")
	for _, f := range zr.File {
		if strings.ReplaceAll(f.Name, "\\", "/") != want {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		defer rc.Close()
		b, _ := io.ReadAll(io.LimitReader(rc, docTextMaxBytes))
		return string(b)
	}
	return ""
}

// docPartNum splits "ppt/slides/slide12.xml" into the text before its number and the
// number itself. Plain string order puts slide10 before slide2, which is not the order the
// file presents.
func docPartNum(name string) (string, int) {
	base := strings.TrimSuffix(name, ".xml")
	i := len(base)
	for i > 0 && base[i-1] >= '0' && base[i-1] <= '9' {
		i--
	}
	if i == len(base) {
		return base, -1
	}
	n, err := parseSmallInt(base[i:])
	if err != nil {
		return base, -1
	}
	return base[:i], n
}

// sortDocParts orders parts by their number, then by name for anything without one.
func sortDocParts(names []string) {
	sort.Slice(names, func(i, j int) bool {
		pi, ni := docPartNum(names[i])
		pj, nj := docPartNum(names[j])
		if pi != pj {
			return pi < pj
		}
		if ni != nj {
			return ni < nj
		}
		return names[i] < names[j]
	})
}

// xmlText pulls the character data out of an XML fragment, putting a newline at
// every element in newlineAt (paragraphs, rows, slides).
func xmlText(raw string, newlineAt map[string]bool) string {
	dec := xml.NewDecoder(strings.NewReader(raw))
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			if t.Name.Local == "tab" {
				b.WriteString("\t")
			}
		case xml.EndElement:
			if newlineAt[t.Name.Local] {
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

func tidyDocText(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func docxText(zr *zip.ReadCloser) string {
	raw := zipFileText(zr, "word/document.xml")
	return tidyDocText(xmlText(raw, map[string]bool{"p": true, "br": true, "tr": true, "tc": true}))
}

// relTargets maps relationship ids to real part names for one OOXML part, so a slide or
// sheet can be found by the id the document lists it with.
func relTargets(zr *zip.ReadCloser, relsPath, baseDir string) map[string]string {
	out := map[string]string{}
	raw := zipFileText(zr, relsPath)
	if raw == "" {
		return out
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		id, target := "", ""
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "Id":
				id = a.Value
			case "Target":
				target = a.Value
			}
		}
		if id == "" || target == "" {
			continue
		}
		if !strings.HasPrefix(target, "/") {
			target = path.Join(baseDir, target)
		}
		out[id] = strings.TrimPrefix(path.Clean(target), "/")
	}
	return out
}

// docPartOrder reads the ids a container part lists, in the order it lists them. This is
// the order the person sees: file names only agree with it by accident.
func docPartOrder(zr *zip.ReadCloser, partPath, relsPath, baseDir, elem string) []string {
	rels := relTargets(zr, relsPath, baseDir)
	raw := zipFileText(zr, partPath)
	if raw == "" || len(rels) == 0 {
		return nil
	}
	var order []string
	dec := xml.NewDecoder(strings.NewReader(raw))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != elem {
			continue
		}
		for _, a := range se.Attr {
			if !strings.EqualFold(a.Name.Local, "id") {
				continue
			}
			if t := rels[a.Value]; t != "" {
				order = append(order, t)
				break
			}
		}
	}
	return order
}

func pptxText(zr *zip.ReadCloser) string {
	var slides []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides = append(slides, f.Name)
		}
	}
	// the presentation's own order first (a person can reorder slides), then anything the
	// order does not mention, by number
	if order := docPartOrder(zr, "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels", "ppt", "sldId"); len(order) > 0 {
		seen := map[string]bool{}
		var out []string
		for _, name := range order {
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
		for _, name := range slides {
			if !seen[name] {
				out = append(out, name)
			}
		}
		slides = out
	} else {
		sortDocParts(slides) // no order part: slide10 comes after slide2, not before it
	}
	var b strings.Builder
	for i, name := range slides {
		b.WriteString("--- شريحة " + itoaSD(i+1) + " ---\n")
		b.WriteString(tidyDocText(xmlText(zipFileText(zr, name), map[string]bool{"p": true, "br": true})))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// xlsxText reads the shared strings and then every worksheet, row by row.
func xlsxText(zr *zip.ReadCloser) string {
	var shared []string
	raw := zipFileText(zr, "xl/sharedStrings.xml")
	if raw != "" {
		dec := xml.NewDecoder(strings.NewReader(raw))
		var cur strings.Builder
		inSI := false
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "si" {
					inSI = true
					cur.Reset()
				}
			case xml.CharData:
				if inSI {
					cur.Write(t)
				}
			case xml.EndElement:
				if t.Name.Local == "si" {
					shared = append(shared, cur.String())
					inSI = false
				}
			}
		}
	}
	var sheets []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheets = append(sheets, f.Name)
		}
	}
	// the workbook's own sheet order first (a person can reorder sheets), then the rest
	if order := docPartOrder(zr, "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl", "sheet"); len(order) > 0 {
		seen := map[string]bool{}
		var out []string
		for _, name := range order {
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
		for _, name := range sheets {
			if !seen[name] {
				out = append(out, name)
			}
		}
		sheets = out
	} else {
		sortDocParts(sheets) // sheet10 comes after sheet2, not before it
	}
	var out []string
	for i, name := range sheets {
		out = append(out, "--- شيت "+itoaSD(i+1)+" ---")
		dec := xml.NewDecoder(strings.NewReader(zipFileText(zr, name)))
		var row []string
		cellType := ""
		inFormula := false
		var cell strings.Builder
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "c":
					cellType = ""
					inFormula = false
					cell.Reset()
					for _, a := range t.Attr {
						if a.Name.Local == "t" {
							cellType = a.Value
						}
					}
				case "f":
					// <f> is the formula, <v> is what the cell shows. Concatenating both
					// produced "SUM(B1:B2)3" instead of 3.
					inFormula = true
				case "v", "t":
					// value text follows
				}
			case xml.CharData:
				if !inFormula {
					cell.Write(t)
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "f":
					inFormula = false
				case "c":
					v := strings.TrimSpace(cell.String())
					if cellType == "s" {
						if n, err := parseSmallInt(v); err == nil && n >= 0 && n < len(shared) {
							v = shared[n]
						}
					}
					row = append(row, v)
				case "row":
					out = append(out, strings.Join(row, " | "))
					row = nil
				}
			}
		}
	}
	return tidyDocText(strings.Join(out, "\n"))
}

// parseSmallInt keeps the xlsx shared-string lookup dependency free.
func parseSmallInt(s string) (int, error) {
	if s == "" {
		return -1, errors.New("empty")
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1, errors.New("not a number")
		}
		n = n*10 + int(r-'0')
		if n > 1<<20 {
			return -1, errors.New("too big")
		}
	}
	return n, nil
}

// docTextPathAllowed keeps /api/doctext inside the owner's own working places:
// the app's folder, the home folder and the temp folder. System paths and the
// files that hold keys or credentials are refused, so the endpoint cannot be
// turned into a reader for /etc/shadow or ~/.ssh/id_rsa.
// It returns the resolved real path, so the caller reads the very file that was
// checked instead of the link that was checked.
func (g *Gateway) docTextPathAllowed(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errors.New("مسار مش مفهوم")
	}
	abs = filepath.Clean(abs)
	given := abs // as typed, before links are resolved: junction checks need the real chain
	// Resolve the real path first: a symlink inside the home folder that points at
	// /etc/passwd or at a credential file has to be judged by where it lands, not
	// by where it sits.
	if real, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		abs = filepath.Clean(real)
	} else if fi, lerr := os.Lstat(abs); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		// a link whose target cannot be resolved (broken, or pointing at a path that
		// does not exist on this machine): its target is unknown, so it is refused
		return "", errors.New("الملف ده رابط (symlink) مش قادر أوصل لهدفه، مش هقراه")
	} else if dir, derr := filepath.EvalSymlinks(filepath.Dir(abs)); derr == nil {
		// The file itself does not exist yet (or is a broken link): judge the
		// folder it would live in, so a link into a keys folder still fails.
		abs = filepath.Join(dir, filepath.Base(abs))
	}
	low := strings.ToLower(filepath.ToSlash(abs))
	for _, bad := range []string{"/.ssh/", "/.aws/", "/.gnupg/", "/.docker/", "/.kube/", "/.config/gh/"} {
		if strings.Contains(low+"/", bad) {
			return "", errors.New("المسار ده جوه مجلد مفاتيح، مش هقراه")
		}
	}
	if secretName(abs) {
		return "", errors.New("الملف ده شكله ملف سر (مفتاح أو بيانات دخول)، مش هقراه")
	}
	// Project folders only (A20): the project roots and the app's own upload folder.
	// The home folder, Documents, the app's config and data folders, temp and any other
	// drive or UNC share are not readable through this route.
	// A20b: the roots come from the mode the owner chose (default: those two). The same
	// rules apply in every mode, and the app's own data folder stays closed in all of them.
	for _, root := range g.accessRoots() {
		if got, err := confineAbs(root, given); err == nil {
			if real, e := filepath.EvalSymlinks(got); e == nil {
				got = real
			}
			if g.accessClosed(got) {
				return "", errors.New("فولدر بيانات البرنامج مقفول في كل الأوضاع")
			}
			if secretName(got) {
				return "", errors.New("الملف ده شكله ملف سر (مفتاح أو بيانات دخول)، مش هقراه")
			}
			return got, nil
		}
	}
	return "", errors.New("المسار بره المسموح في وضع الوصول الحالي (" + accLabel(g.accessLoad().Mode) + "). غيّر الوضع من الإعدادات لو عايز.")
}

func (g *Gateway) registerDocText(mux *http.ServeMux) {
	g.regAPI(mux, "/api/doctext", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSpace(r.URL.Query().Get("path"))
		if path == "" && r.Method == http.MethodPost {
			var in struct {
				Path string `json:"path"`
			}
			if readJSONBody(w, r, &in) {
				path = strings.TrimSpace(in.Path)
			}
		}
		if path == "" {
			jsonOut(w, map[string]any{"ok": false, "hint": "ابعت مسار الملف في path. المدعوم: " + strings.Join(docTextSupported(), ", ")})
			return
		}
		// The endpoint reads a file for the owner, so it stays inside the places the
		// owner works in and away from the files that hold credentials.
		real, err := g.docTextPathAllowed(path)
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "hint": err.Error()})
			return
		}
		text, kind, err := docTextFromFile(real)
		if err != nil {
			jsonOut(w, map[string]any{"ok": false, "kind": kind, "hint": err.Error()})
			return
		}
		res := map[string]any{"ok": true, "kind": kind, "chars": len(text), "text": text, "local_only": true}
		if text == "" {
			res["hint"] = "الملف اتقرا بس مفيش نص جواه"
		}
		jsonOut(w, res)
	})
	g.regAPI(mux, "/api/doctext/status", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"supported": docTextSupported(), "pdf": "نص فقط، بدون OCR",
			"note": "كل التحويل بيحصل محليًا بالـstdlib. مفيش أي رفع لأي خدمة."})
	})
}

// pathUnder reports whether dir is inside root (both resolved, compared with the
// OS's own case rules by filepath.Rel).
func pathUnder(root, dir string) bool {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if d, err := filepath.EvalSymlinks(dir); err == nil {
		dir = d
	}
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
