package app

import (
	"os"
	"strings"
	"testing"
)

const ytScript = "زينوكس بيجمع كل حساباتك في مكان واحد وبيختار النموذج المناسب لوحده.\n" +
	"لما حساب يخلص، البرنامج بيحوّل الطلب لحساب تاني من غير ما تقطع.\n" +
	"وفيه فحص للمشروع بيقولك إيه اللي ناقص قبل ما تسلم.\n" +
	"التسويق بيقيس الزيارات ونقطة التوقف من غير كوكيز.\n" +
	"كل حاجة بتشتغل على جهازك، ومفيش مفتاح بيتسجل في اللوج."

func TestYTScenesHaveRealTimingsAndSRT(t *testing.T) {
	p := ytPackageFor("zaynox", "شرح زينوكس في دقيقة", ytScript)
	if len(p.Scenes) < 4 {
		t.Fatalf("scenes=%d, want at least 4", len(p.Scenes))
	}
	at := 0.0
	for i, s := range p.Scenes {
		if s.Start != at {
			t.Fatalf("scene %d starts at %v, want %v", s.N, s.Start, at)
		}
		if s.Seconds < 3 || s.Seconds > 12 {
			t.Fatalf("scene %d runs %ds", s.N, s.Seconds)
		}
		if s.End != s.Start+float64(s.Seconds) {
			t.Fatalf("scene %d end %v", s.N, s.End)
		}
		if s.Text == "" || s.Color == "" {
			t.Fatalf("scene %d is empty", s.N)
		}
		at = s.End
		_ = i
	}
	if p.Total != int(at) {
		t.Fatalf("total=%d, last scene ends at %v", p.Total, at)
	}
	cues := strings.Count(p.SRT, "-->")
	if cues != len(p.Scenes) {
		t.Fatalf("SRT has %d cues for %d scenes", cues, len(p.Scenes))
	}
	if !strings.HasPrefix(p.SRT, "1\n00:00:00,000 --> ") {
		t.Fatalf("first cue is %q", p.SRT[:40])
	}
}

func TestYTMetadataFitsYouTubeLimits(t *testing.T) {
	long := strings.Repeat("عنوان طويل جدا ", 30)
	// a full minute of narration, because YouTube chapters need a 30 second video
	p := ytPackageFor("zaynox", long, strings.Repeat(ytScript+"\n", 4))
	if n := len([]rune(p.Title)); n > 100 {
		t.Fatalf("title is %d runes, YouTube allows 100", n)
	}
	if n := len([]rune(p.Description)); n > 5000 {
		t.Fatalf("description is %d runes, YouTube allows 5000", n)
	}
	if n := len(strings.Join(p.Tags, ",")); n > 500 {
		t.Fatalf("tags take %d characters, YouTube allows 500", n)
	}
	if len(p.Chapters) == 0 {
		t.Fatalf("a %d second video should have chapters", p.Total)
	}
	if len(p.Chapters) < 3 {
		t.Fatalf("chapters=%d, YouTube needs at least 3", len(p.Chapters))
	}
	if p.Chapters[0].At != "0:00" {
		t.Fatalf("first chapter starts at %q", p.Chapters[0].At)
	}
	for _, c := range p.Chapters {
		if c.Seconds < 10 {
			t.Fatalf("chapter at %s is %ds, YouTube needs 10", c.At, c.Seconds)
		}
		if c.Title == "" {
			t.Fatalf("chapter at %s has no title", c.At)
		}
	}
}

func TestYTShortClipSaysWhyThereAreNoChapters(t *testing.T) {
	p := ytPackageFor("zaynox", "مقطع قصير", "جملة واحدة بس.")
	if p.Total >= 30 {
		t.Fatalf("total=%d, the test wanted a short clip", p.Total)
	}
	if len(p.Chapters) != 0 {
		t.Fatalf("chapters=%v, a short clip cannot have chapters", p.Chapters)
	}
	dir := t.TempDir()
	g := testGW(t)
	files, video, note := g.ytSave(p, dir)
	if len(files) < 3 {
		t.Fatalf("files=%v, want the storyboard, srt and md", files)
	}
	if video != "" {
		if fi, err := os.Stat(video); err != nil || fi.Size() < 1000 {
			t.Fatalf("video=%q but the file is not real: %v", video, err)
		}
		if note != "" {
			t.Fatalf("video=%q and note=%q: one of them is lying", video, note)
		}
	} else if !strings.Contains(note, "ffmpeg") {
		t.Fatalf("no video and no honest reason: note=%q", note)
	}
	md, err := os.ReadFile(dir + "/video.md")
	if err != nil {
		t.Fatalf("md not written: %v", err)
	}
	if !strings.Contains(string(md), "مفيش فصول") {
		t.Fatalf("the md should say why a short clip has no chapters")
	}
	if _, err := os.Stat(dir + "/video-storyboard.json"); err != nil {
		t.Fatalf("storyboard not written: %v", err)
	}
}

func TestYTSaveRendersARealVideoWhenFfmpegExists(t *testing.T) {
	if lookPathFn == nil {
		t.Skip("ENV-SKIP: no lookPathFn")
	}
	if _, err := lookPathFn("ffmpeg"); err != nil {
		t.Skip("ENV-SKIP: ffmpeg not installed here, the package files are still covered above")
	}
	g := testGW(t)
	dir := t.TempDir()
	p := ytPackageFor("zaynox", "شرح زينوكس", ytScript)
	files, video, note := g.ytSave(p, dir)
	if note != "" || video == "" {
		t.Fatalf("note=%q video=%q, want a real mp4", note, video)
	}
	fi, err := os.Stat(video)
	if err != nil || fi.Size() < 1000 {
		t.Fatalf("video file is not real: %v", err)
	}
	found := false
	for _, f := range files {
		if f == video {
			found = true
		}
	}
	if !found {
		t.Fatalf("video %q is not in the file list %v", video, files)
	}
}
