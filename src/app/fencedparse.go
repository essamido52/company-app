package app

import (
	"path/filepath"
	"regexp"
	"strings"
)

// 182: الموديل ساعات بيرد نص عادي فيه بلوك كود مسوّر بدل صيغة الملفات، والنقطة كانت
// بتفشل رغم إن الكود موجود في الرد. من هنا: بنستخرج البلوك كملف، بناخد المسار من
// عنوان قبله أو من أول سطر تعليق جواه أو من الملف اللي النقطة بتستهدفه.

// pathInTextRe يطلع مسار ملف من نص حر.
var pathInTextRe = regexp.MustCompile("(?i)[A-Za-z0-9_./\\\\-]+\\.(?:go|js|mjs|cjs|ts|tsx|jsx|py|rs|java|cs|rb|php|cc|cpp|c|h|hpp|swift|kt|sh|json|mod|sum|ya?ml|toml|md|txt|css|html|sql)")

// firstPath returns the first file path written in s, cleaned for the project.
func firstPath(s string) string {
	m := pathInTextRe.FindString(strings.ReplaceAll(s, "\\", "/"))
	if m == "" {
		return ""
	}
	return strings.TrimLeft(filepath.ToSlash(m), "./")
}

// fencedExtract is one file pulled out of a fenced block, with the line it started on.
type fencedExtract struct {
	Path    string
	Content string
	Line    int
}

// parseFencedFiles pulls every fenced code block out of a reply and gives it a path:
// the nearest heading above it, a path in its first comment line, or the target file.
func parseFencedFiles(reply, target string) []fencedExtract {
	lines := strings.Split(reply, "\n")
	var out []fencedExtract
	for i := 0; i < len(lines); i++ {
		ln := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(ln, "```") {
			continue
		}
		start := i
		// مسار من عنوان قريب فوق البلوك
		path := ""
		for j := start - 1; j >= 0 && j >= start-4; j-- {
			up := strings.TrimSpace(lines[j])
			if up == "" {
				continue
			}
			if p := firstPath(up); p != "" && !strings.HasPrefix(up, "```") {
				path = p
			}
			break
		}
		// محتوى البلوك
		var body []string
		closed := false
		j := start + 1
		for ; j < len(lines); j++ {
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
				closed = true
				break
			}
			body = append(body, lines[j])
		}
		if !closed {
			continue
		}
		i = j
		if path == "" { // مسار من أول سطر تعليق جوه البلوك
			for k := 0; k < len(body) && k < 5; k++ {
				t := strings.TrimSpace(body[k])
				if t == "" {
					continue
				}
				if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "--") || strings.HasPrefix(t, ";") {
					path = firstPath(t)
				}
				break
			}
		}
		if path == "" {
			path = target
		}
		if path == "" || len(body) == 0 {
			continue
		}
		out = append(out, fencedExtract{Path: path, Content: strings.Join(body, "\n") + "\n", Line: start + 1})
	}
	return out
}

// targetPathFromItem is the file the item itself names, used when a block has no path.
func targetPathFromItem(text string) string {
	return firstPath(text)
}
