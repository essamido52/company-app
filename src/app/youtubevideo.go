package app

// Item 215: the YouTube part of the marketing module. No Google account, no API,
// no upload: the app prepares a real video package locally (scenes with real
// timings, an SRT file, chapter timestamps, title/description/tags that fit
// YouTube's own limits) and renders an mp4 with ffmpeg when ffmpeg is installed.
// When it is not installed the package is still complete and the answer says so
// instead of pretending a video exists.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type ytScene struct {
	N       int     `json:"n"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Seconds int     `json:"seconds"`
	Text    string  `json:"text"`
	Color   string  `json:"color"`
}

type ytChapter struct {
	At      string `json:"at"`
	Seconds int    `json:"seconds"`
	Title   string `json:"title"`
}

type ytPackage struct {
	Project     string      `json:"project"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tags        []string    `json:"tags"`
	Scenes      []ytScene   `json:"scenes"`
	Chapters    []ytChapter `json:"chapters"`
	SRT         string      `json:"srt"`
	Total       int         `json:"total_seconds"`
	Files       []string    `json:"files"`
	Video       string      `json:"video,omitempty"`
	Note        string      `json:"note,omitempty"`
}

var ytSentSplit = regexp.MustCompile(`[.!?؟…]+`)

// ytSentences cuts the script into the sentences that become scenes. Short
// fragments are glued to the one before them so a scene is never a lone word.
func ytSentences(script string) []string {
	var out []string
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, part := range ytSentSplit.Split(line, -1) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if len(out) > 0 && len([]rune(part)) < 25 {
				out[len(out)-1] = out[len(out)-1] + "، " + part
				continue
			}
			out = append(out, part)
		}
	}
	return out
}

var ytPalette = []string{"1f2937", "374151", "1e3a8a", "065f46", "4b5563", "111827"}

// ytSecondsFor is a real reading speed: Arabic narration is about two and a half
// words a second, and a scene never runs shorter than three seconds or longer
// than twelve.
func ytSecondsFor(text string) int {
	words := len(strings.Fields(text))
	sec := int(float64(words)/2.5 + 0.5)
	if sec < 3 {
		sec = 3
	}
	if sec > 12 {
		sec = 12
	}
	return sec
}

func ytStamp(sec float64) string {
	total := int(sec)
	ms := int((sec - float64(total)) * 1000)
	return fmt.Sprintf("%02d:%02d:%02d,%03d", total/3600, (total%3600)/60, total%60, ms)
}

func ytClock(sec int) string {
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func ytTrim(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}

// ytPackageFor builds the whole package from the script. Everything here is
// derived from the text: timings, SRT cues, chapters and metadata.
func ytPackageFor(project, title, script string) ytPackage {
	p := ytPackage{Project: project, Title: ytTrim(strings.TrimSpace(title), 100)}
	if p.Title == "" {
		p.Title = "فيديو " + project
	}
	sentences := ytSentences(script)
	at := 0.0
	for i, s := range sentences {
		sec := ytSecondsFor(s)
		p.Scenes = append(p.Scenes, ytScene{N: i + 1, Start: at, End: at + float64(sec), Seconds: sec, Text: s, Color: ytPalette[i%len(ytPalette)]})
		at += float64(sec)
	}
	p.Total = int(at)
	var cues []string
	for _, s := range p.Scenes {
		cues = append(cues, fmt.Sprintf("%d\n%s --> %s\n%s\n", s.N, ytStamp(s.Start), ytStamp(s.End), s.Text))
	}
	p.SRT = strings.Join(cues, "\n")
	p.Chapters = ytChapters(p.Scenes, p.Total)
	p.Tags = ytTags(project, p.Title)
	p.Description = ytDescription(p)
	return p
}

// ytChapters groups scenes into chapters YouTube accepts: the first at 0:00, at
// least three of them, and none shorter than ten seconds. A video too short for
// that gets no chapters at all, and the answer says why.
func ytChapters(scenes []ytScene, total int) []ytChapter {
	if total < 30 || len(scenes) == 0 {
		return nil
	}
	var ch []ytChapter
	cur := 0
	start := 0
	title := scenes[0].Text
	for _, s := range scenes {
		cur += s.Seconds
		if cur >= 20 {
			ch = append(ch, ytChapter{At: ytClock(start), Seconds: cur, Title: ytTrim(title, 60)})
			start += cur
			cur = 0
			if s.N < len(scenes) {
				title = scenes[s.N].Text
			}
		}
	}
	if cur > 0 {
		if len(ch) > 0 && cur < 10 {
			ch[len(ch)-1].Seconds += cur
		} else {
			ch = append(ch, ytChapter{At: ytClock(start), Seconds: cur, Title: ytTrim(title, 60)})
		}
	}
	if len(ch) < 3 {
		ch = nil
		each := total / 3
		rest := total - each*2
		starts := []int{0, each, each + rest}
		lens := []int{each, rest, each}
		for i := range starts {
			t := scenes[0].Text
			for _, s := range scenes {
				if int(s.Start) <= starts[i] {
					t = s.Text
				}
			}
			ch = append(ch, ytChapter{At: ytClock(starts[i]), Seconds: lens[i], Title: ytTrim(t, 60)})
		}
	}
	for _, c := range ch {
		if c.Seconds < 10 {
			return nil
		}
	}
	return ch
}

// ytTags stays inside YouTube's 500 character budget for the whole tag list.
func ytTags(project, title string) []string {
	base := []string{project, "زينوكس", "شرح", "AI", "برمجة"}
	seen := map[string]bool{}
	var out []string
	add := func(t string) bool {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			return true
		}
		if len(strings.Join(append(out, t), ",")) > 480 {
			return false
		}
		seen[t] = true
		out = append(out, t)
		return true
	}
	for _, t := range base {
		add(t)
	}
	for _, w := range strings.Fields(title) {
		if !add(strings.Trim(w, "،,.!?؟")) {
			break
		}
	}
	return out
}

func ytDescription(p ytPackage) string {
	var b strings.Builder
	b.WriteString(p.Title)
	b.WriteString("\n\n")
	for _, c := range p.Chapters {
		b.WriteString(c.At + " " + c.Title + "\n")
	}
	if len(p.Chapters) > 0 {
		b.WriteString("\n")
	}
	if len(p.Scenes) > 0 {
		b.WriteString(ytTrim(p.Scenes[0].Text, 300))
		b.WriteString("\n\n")
	}
	b.WriteString("اتعمل بـ Zaynox")
	return ytTrim(b.String(), 5000)
}

func ytSlug(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = s[:40]
	}
	if s == "" {
		s = "video"
	}
	return s
}

// ytSave writes the package into the project and renders the mp4 when ffmpeg is
// on the machine. It returns the files it wrote, the video path (empty when no
// ffmpeg) and a sentence the owner can read.
func (g *Gateway) ytSave(p ytPackage, dir string) ([]string, string, string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", "مقدرتش أعمل مجلد الفيديو: " + err.Error()
	}
	slug := ytSlug(p.Title)
	var files []string
	write := func(name string, b []byte) {
		full := filepath.Join(dir, name)
		if os.WriteFile(full, b, 0o644) == nil {
			files = append(files, full)
		}
	}
	sb, _ := json.MarshalIndent(p, "", "  ")
	write(slug+"-storyboard.json", sb)
	write(slug+".srt", []byte(p.SRT))
	var md strings.Builder
	md.WriteString("# " + p.Title + "\n\n")
	md.WriteString("## الوصف\n\n" + p.Description + "\n\n")
	md.WriteString("## التاجات\n\n" + strings.Join(p.Tags, ", ") + "\n\n")
	md.WriteString("## الفصول\n\n")
	if len(p.Chapters) == 0 {
		md.WriteString("مفيش فصول: الفيديو أقصر من ٣٠ ثانية، ويوتيوب محتاج ٣ فصول كل واحد ١٠ ثواني على الأقل.\n")
	} else {
		for _, c := range p.Chapters {
			md.WriteString("- " + c.At + " " + c.Title + "\n")
		}
	}
	md.WriteString("\n## المشاهد\n\n| # | من | لـ | النص |\n|---|---|---|---|\n")
	for _, s := range p.Scenes {
		md.WriteString(fmt.Sprintf("| %d | %s | %s | %s |\n", s.N, ytStamp(s.Start), ytStamp(s.End), s.Text))
	}
	write(slug+".md", []byte(md.String()))

	if lookPathFn == nil {
		return files, "", "ffmpeg مش متاح، فالفيديو نفسه مش اتعمل. السكربت والمشاهد والعناوين جاهزين."
	}
	if _, err := lookPathFn("ffmpeg"); err != nil {
		return files, "", "ffmpeg مش متثبت على الجهاز، فالفيديو نفسه مش اتعمل. السكربت والمشاهد والعناوين والفصول جاهزين، وتقدر تثبت ffmpeg من صفحة العدة."
	}
	if len(p.Scenes) == 0 {
		return files, "", "السكربت فاضي، فمفيش فيديو يتعمل."
	}
	out := filepath.Join(dir, slug+".mp4")
	args := []string{"-y", "-loglevel", "error"}
	var chain strings.Builder
	for i, s := range p.Scenes {
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("color=c=0x%s:s=1280x720:r=25:d=%d", s.Color, s.Seconds))
		chain.WriteString(fmt.Sprintf("[%d:v]", i))
	}
	chain.WriteString(fmt.Sprintf("concat=n=%d:v=1:a=0[v]", len(p.Scenes)))
	args = append(args, "-filter_complex", chain.String(), "-map", "[v]", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "faststart", out)
	o, _, ok := run(dir, 5*time.Minute, "ffmpeg", args...)
	if !ok {
		return files, "", "ffmpeg رجع خطأ فالفيديو مش اتعمل: " + firstLines(o, 2)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() < 1000 {
		return files, "", "ffmpeg خلص من غير ما يكتب ملف فيديو."
	}
	files = append(files, out)
	return files, out, ""
}

func (g *Gateway) handleYouTube(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "POST بس")
		return
	}
	var in struct {
		Project string `json:"project"`
		Title   string `json:"title"`
		Script  string `json:"script"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	if !g.okProject(w, in.Project) {
		return
	}
	if strings.TrimSpace(in.Script) == "" {
		writeErr(w, 400, "اكتب السكربت الأول")
		return
	}
	p := ytPackageFor(in.Project, in.Title, in.Script)
	dir := filepath.Join(g.projectDir(in.Project), "media", "youtube")
	files, video, note := g.ytSave(p, dir)
	p.Files = files
	p.Video = video
	p.Note = note
	jsonOut(w, map[string]any{"ok": note == "", "package": p, "files": files, "video": video, "note": note,
		"message": ytMessage(p, video, note)})
}

func ytMessage(p ytPackage, video, note string) string {
	if note != "" {
		return note
	}
	return fmt.Sprintf("الفيديو اتعمل: %d مشهد، %d ثانية، %d فصل. الملف: %s", len(p.Scenes), p.Total, len(p.Chapters), video)
}
