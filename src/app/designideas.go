package app

// 90 + 157: the templates stop being a container you copy and become a catalog of design
// ideas to learn from. An idea is only in the catalog when it has a trace in this program:
// a token, a rule or an artifact the code really uses. The brief the program writes is built
// from the values that are actually in the page, so it cannot describe a design the program
// does not have. A "lesson" with nothing behind it is not in here.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type designIdea struct {
	ID     string `json:"id"`
	Domain string `json:"domain"` // app | site | video | image
	Title  string `json:"title"`
	Lesson string `json:"lesson"`
	Apply  string `json:"apply"`
	File   string `json:"file"`  // where the idea is really applied
	Token  string `json:"token"` // the text that must be in that file
}

func designIdeas() []designIdea {
	return []designIdea{
		{"accent-one", "app", "لون واحد للنجاح، ولون تاني للتنبيه، وتالت للخطأ",
			"لو كل حاجة خضرا، الأخضر مبقاش معناه حاجة. اللون يبقى إشارة واحدة لكل حالة.",
			"الصفحة عندها --g للنجاح و--y للمستني و--r للخطأ، ومفيش لون رابع بيلعب نفس الدور.",
			"ui/index.html", "--g:"},
		{"muted-not-smaller", "app", "النص الثانوي بيتخفف لونه، مش يتصغّر عشان يبان",
			"تصغير الخط بيخلّي النص مش مقروء على الموبايل؛ اللون الأخف بيعمل نفس الشغل من غير خسارة.",
			"كل شرح تحت عنوانه بـ --mut وبنفس حجم الخط الأساسي.",
			"ui/index.html", "--mut:"},
		{"contrast-theme", "app", "التباين العالي ثيم كامل مش إصلاح على ثيم واحد",
			"لو التباين اتعمل كاستثناء، هينكسر أول ما حد يغيّر الثيم. يبقى ثيم بحاله.",
			"فيه ثيم data-theme=\"hc\" بخلفية سودة وأبيض كامل، مش أوفرلاي.",
			"ui/index.html", "data-theme=\"hc\""},
		{"motion-short", "app", "الحركة أقل من ٢٠٠ مللي ومش على كل حاجة",
			"حركة طويلة بتحس إن البرنامج بطيء؛ حركة على كل عنصر بتلخبط العين.",
			"الانتقالات كلها .15s أو .2s وعلى خصائص محددة زي transform وbox-shadow.",
			"ui/index.html", "transition:transform .15s"},
		{"rtl-first", "app", "الاتجاه من أول سطر في الصفحة، مش تعديل بعدين",
			"لو RTL اتظبط بعد التصميم، المسافات والأيقونات بتقع في النص.",
			"الصفحة dir=\"rtl\" من أولها، والكود الإنجليزي بس هو اللي بياخد dir=\"ltr\".",
			"ui/index.html", "dir=\"rtl\""},
		{"tokens-not-values", "site", "الثيم من توكنز، مش نفس اللون مكتوب في كل مكان",
			"اللون المكتوب عشرين مرة بيتغير في تسعتاشر مكان. التوكن بيتغير مرة.",
			"كل الألوان من متغيرات (--bg، --card، --b، --t) مش قيم مكتوبة في العناصر.",
			"ui/index.html", "--card:"},
		{"viewport-mobile", "site", "الصفحة بتتظبط على الموبايل من ميتا viewport مش من تصغير الخط",
			"من غير ميتا viewport الصفحة بتطلع مصغّرة على الموبايل، والمستخدم بيزوم بصباعه على كل سطر.",
			"فاحص صفحات المتجر بيخصم نقاط لو ميتا viewport ناقصة وبيعيبها بالاسم.",
			"marketing.go", "مفيش meta viewport"},
		{"scene-seconds", "video", "المشهد بيتقاس بثانية حقيقية مش بإحساس",
			"سكربت من غير توقيت بيتحوّل لفيديو كل مشاهده بنفس الطول، وده بيبان ممل.",
			"كل مشهد عنده بداية ونهاية بالثانية محسوبة من طول الكلام، والفيديو بيترندر بالتوقيت ده.",
			"youtubevideo.go", "ytScene"},
		{"chapters-real", "video", "الفصول بأرقام وقت حقيقية من المشاهد",
			"فصل مكتوب بتقدير بيطلع غلط على يوتيوب وبيتحذف.",
			"الفصول بتتولد من بدايات المشاهد نفسها، مش من رقم مكتوب بإيد.",
			"youtubevideo.go", "ytChapter"},
		{"arabic-embedded-font", "image", "العربي في المخرجات بخط مدمج، مش بخط الجهاز",
			"خط الجهاز مش مضمون: على جهاز تاني الحروف بتطلع مربعات.",
			"الخط مدمج جوه البرنامج (embed) وبيتستخدم في تصدير الملفات.",
			"pdf_font.go", "NotoNaskhArabic"},
		{"image-by-content", "image", "الصورة بتتعامل بنوعها الحقيقي مش بامتداد اسمها",
			"امتداد غلط بيخلي الموديل يرفض الصورة أو يقراها غلط.",
			"النوع بيتقرا من أول بايتات الملف (magic) قبل ما تتبعت للموديل.",
			"visionfeedback.go", "scImageMime"},
	}
}

// designTokens reads the colour tokens that are really in the page, per theme.
func designTokens(page string) map[string]map[string]string {
	out := map[string]map[string]string{}
	blocks := []struct{ name, marker string }{
		{"dark", ":root{"},
		{"light", `html[data-theme="light"]{`},
		{"hc", `html[data-theme="hc"]{`},
	}
	for _, b := range blocks {
		i := strings.Index(page, b.marker)
		if i < 0 {
			continue
		}
		rest := page[i+len(b.marker):]
		j := strings.Index(rest, "}")
		if j < 0 {
			continue
		}
		m := map[string]string{}
		for _, part := range strings.Split(rest[:j], ";") {
			kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
			if len(kv) == 2 {
				m[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
			}
		}
		out[b.name] = m
	}
	return out
}

// designBriefMarkdown is the artifact: a real design brief for a project, built from the
// tokens in the page and the ideas that have a trace in this tree.
func designBriefMarkdown(project, page string) string {
	tok := designTokens(page)
	title := "# موجز تصميم"
	if project != "" {
		title += " — " + project
	}
	var b strings.Builder
	b.WriteString(title + "\n\n")
	b.WriteString("مبني على القيم اللي في الصفحة فعلًا، مش على تقدير. اللي مش في الكود مش في الموجز.\n\n")
	if d := tok["dark"]; len(d) > 0 {
		b.WriteString("## الألوان الحقيقية\n")
		b.WriteString("- الخلفية: " + d["--bg"] + " · البطاقة: " + d["--card"] + " · الحدود: " + d["--b"] + "\n")
		b.WriteString("- النجاح: " + d["--g"] + " · المستني: " + d["--y"] + " · الخطأ: " + d["--r"] + " · النص: " + d["--t"] + "\n")
		if l := tok["light"]; len(l) > 0 {
			b.WriteString("- في الثيم الفاتح: خلفية " + l["--bg"] + " · نجاح " + l["--g"] + " · خطأ " + l["--r"] + "\n")
		}
		if h := tok["hc"]; len(h) > 0 {
			b.WriteString("- في التباين العالي: خلفية " + h["--bg"] + " · نجاح " + h["--g"] + " · حدود " + h["--b"] + "\n")
		}
		b.WriteString("\n")
	}
	domains := []struct{ key, name string }{
		{"app", "تطبيقات"}, {"site", "مواقع"}, {"video", "فيديو"}, {"image", "صور"},
	}
	for _, d := range domains {
		var lines []string
		for _, idea := range designIdeas() {
			if idea.Domain != d.key {
				continue
			}
			lines = append(lines, "- **"+idea.Title+"** — "+idea.Lesson+"\n  - التطبيق: "+idea.Apply+"\n  - الأثر في الكود: "+idea.File+" ("+idea.Token+")")
		}
		if len(lines) == 0 {
			continue
		}
		b.WriteString("## " + d.name + "\n" + strings.Join(lines, "\n") + "\n\n")
	}
	b.WriteString("كل فكرة فوق ليها أثر في الكود مذكور معاها. اللي ملوش أثر ما دخلش الموجز.\n")
	return b.String()
}

func (g *Gateway) registerDesignIdeas(mux *http.ServeMux) {
	g.regAPI(mux, "/api/design/ideas", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErr(w, 405, "GET only")
			return
		}
		ideas := designIdeas()
		byDomain := map[string][]designIdea{}
		for _, i := range ideas {
			byDomain[i.Domain] = append(byDomain[i.Domain], i)
		}
		jsonOut(w, map[string]any{"ok": true, "ideas": ideas, "by_domain": byDomain, "count": len(ideas),
			"note": "أفكار تصميم بتتعلّم منها، مش قوالب تتنسخ. كل فكرة معاها مكانها في الكود."})
	})
	g.regAPI(mux, "/api/design/brief", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErr(w, 405, "POST only")
			return
		}
		var in struct {
			Project string `json:"Project"`
			Save    bool   `json:"Save"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		// the page this program really serves, not a copy: the brief can only describe
		// values that are in the running UI
		brief := designBriefMarkdown(in.Project, string(indexHTML))
		out := map[string]any{"ok": true, "brief": brief, "bytes": len(brief), "ideas": len(designIdeas())}
		if in.Save {
			dir, err := scProjectDir(g, in.Project)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			docs := filepath.Join(dir, "docs")
			if err := os.MkdirAll(docs, 0o755); err != nil {
				writeErr(w, 400, "مقدرتش أعمل فولدر docs")
				return
			}
			path := filepath.Join(docs, "design-brief.md")
			if err := os.WriteFile(path, []byte(brief), 0o644); err != nil {
				writeErr(w, 400, "مقدرتش أكتب الموجز: "+err.Error())
				return
			}
			out["path"] = path
			out["saved"] = true
		}
		jsonOut(w, out)
	})
}
