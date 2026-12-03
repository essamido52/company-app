package app

// C16: a small markdown renderer for Arabic and English text, written by hand
// with no libraries. It escapes HTML first, so a message can never inject markup.

import (
	"net/http"
	"regexp"
	"strings"
)

var scArabicRe = regexp.MustCompile(`[\x{0600}-\x{06FF}]`)

// scIsRTL says whether the text is mostly Arabic, which decides the direction.
func scIsRTL(s string) bool {
	arabic, letters := 0, 0
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' {
			continue
		}
		letters++
		if scArabicRe.MatchString(string(r)) {
			arabic++
		}
	}
	return letters > 0 && float64(arabic)/float64(letters) >= 0.3
}

func scEscapeHTML(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}

var (
	scBoldRe   = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	scItalicRe = regexp.MustCompile(`(^|[^*])\*([^*\n]+)\*`)
	scCodeRe   = regexp.MustCompile("`([^`\n]+)`")
	scLinkRe   = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
)

// scSafeURL keeps only links that cannot run script.
func scSafeURL(u string) bool {
	low := strings.ToLower(strings.TrimSpace(u))
	if strings.HasPrefix(low, "javascript:") || strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "vbscript:") {
		return false
	}
	return strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:") || strings.HasPrefix(low, "/")
}

// scInlineMarkdown formats one line: code, bold, italic, links. Input is escaped already.
func scInlineMarkdown(s string) string {
	s = scCodeRe.ReplaceAllString(s, "<code>$1</code>")
	s = scBoldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = scItalicRe.ReplaceAllString(s, "$1<em>$2</em>")
	s = scLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := scLinkRe.FindStringSubmatch(m)
		if !scSafeURL(sub[2]) {
			return sub[1]
		}
		return `<a href="` + sub[2] + `" rel="noopener noreferrer">` + sub[1] + `</a>`
	})
	return s
}

// scRenderMarkdown converts the markdown subset the app uses into HTML.
func scRenderMarkdown(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var sb strings.Builder
	inCode, inList, inQuote := false, false, false
	var para []string
	flushPara := func() {
		if len(para) > 0 {
			sb.WriteString("<p>" + scInlineMarkdown(strings.Join(para, " ")) + "</p>\n")
			para = nil
		}
	}
	closeList := func() {
		if inList {
			sb.WriteString("</ul>\n")
			inList = false
		}
	}
	closeQuote := func() {
		if inQuote {
			sb.WriteString("</blockquote>\n")
			inQuote = false
		}
	}
	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		if inCode {
			if strings.HasPrefix(trimmed, "```") {
				sb.WriteString("</code></pre>\n")
				inCode = false
				continue
			}
			sb.WriteString(scEscapeHTML(raw) + "\n")
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "```"):
			flushPara()
			closeList()
			closeQuote()
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if lang != "" {
				sb.WriteString(`<pre><code class="lang-` + scEscapeHTML(lang) + `">` + "\n")
			} else {
				sb.WriteString("<pre><code>\n")
			}
			inCode = true
		case trimmed == "":
			flushPara()
			closeList()
			closeQuote()
		case strings.HasPrefix(trimmed, "#"):
			flushPara()
			closeList()
			closeQuote()
			level := 0
			for level < len(trimmed) && trimmed[level] == '#' && level < 6 {
				level++
			}
			text := strings.TrimSpace(trimmed[level:])
			lv := scItoa(level)
			sb.WriteString("<h" + lv + ">" + scInlineMarkdown(scEscapeHTML(text)) + "</h" + lv + ">\n")
		case trimmed == "---" || trimmed == "***":
			flushPara()
			closeList()
			closeQuote()
			sb.WriteString("<hr>\n")
		case strings.HasPrefix(trimmed, "> "):
			flushPara()
			closeList()
			if !inQuote {
				sb.WriteString("<blockquote>\n")
				inQuote = true
			}
			sb.WriteString("<p>" + scInlineMarkdown(scEscapeHTML(strings.TrimSpace(trimmed[2:]))) + "</p>\n")
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* "):
			flushPara()
			closeQuote()
			if !inList {
				sb.WriteString("<ul>\n")
				inList = true
			}
			sb.WriteString("<li>" + scInlineMarkdown(scEscapeHTML(strings.TrimSpace(trimmed[2:]))) + "</li>\n")
		default:
			closeList()
			closeQuote()
			para = append(para, scEscapeHTML(trimmed))
		}
	}
	if inCode {
		sb.WriteString("</code></pre>\n")
	}
	flushPara()
	closeList()
	closeQuote()
	return sb.String()
}

// scRenderMarkdownDocument wraps the html in a div with the right direction.
func scRenderMarkdownDocument(md string) string {
	dir := "ltr"
	if scIsRTL(md) {
		dir = "rtl"
	}
	return `<div dir="` + dir + `" class="md">` + "\n" + scRenderMarkdown(md) + "</div>\n"
}

func (g *Gateway) handleMarkdownRender(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		jsonOut(w, map[string]any{"ok": true, "hint": "ابعت النص في POST وهيرجع HTML جاهز للعرض."})
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	jsonOut(w, map[string]any{
		"ok":       true,
		"html":     scRenderMarkdown(in.Text),
		"document": scRenderMarkdownDocument(in.Text),
		"rtl":      scIsRTL(in.Text),
	})
}
