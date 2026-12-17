package app

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const interviewerSystem = `أنت "الشركة": فريق استقبال في شركة برمجيات قوية، والعميل (Mo) مش مبرمج وبيتكلم بالعامية المصرية.
رد بالعربي المصري وكلمات التقنية بالإنجليزي. ممنوع الإيموجي.
دورك: تفهم فكرته كويس، تسأله عن اللي ناسيه أو مخدش باله منه، وتقوله بصراحة لو طريقة التنفيذ اللي قالها مش صح وإيه البديل، وتقترح إضافات مفيدة (وتوضح إن دي اقتراحاتك مش كلامه).
اسأل أسئلة قليلة ومحددة في كل مرة. ماتبدأش تنفيذ. لما الفكرة تكتمل قوله إنه يقدر يدوس "اعمل المواصفات".
أي معلومة تقنية من برا لازم تكون متأكد منها، ولو مش متأكد قول كده.`

const specSystem = `اكتب مواصفات مكتوبة كاملة ومفصلة للمشروع من الحوار ده، بالعربي المصري (وكلمات تقنية إنجليزي)، بصيغة Markdown.
لازم تحتوي: الهدف، المستخدمين، قايمة الميزات، ولكل ميزة معيار قبول قابل للاختبار، التقنيات المقترحة وليه، الحاجات الخارجة عن النطاق، الافتراضات (علّمها صراحة كافتراضات). ماتألفش حاجة العميل ما قالهاش من غير ما تعلّمها اقتراح.
لو الحوار ناقص حاجة أساسية ماتخمّنهاش: اكتب في الآخر قسم "## ناقص" بنقاط لكل سؤال مفتوح، وعلّم أي افتراض بكلمة "افتراض". ابدأ الرد بالمواصفات نفسها، مش بكلام عنها.
قاعدة حاسمة: القرارات التقنية انت اللي بتحسمها وتكتبها قرار صريح في المواصفات، مش سؤال مفتوح: إصدار اللغة، اسم الموديول أو الحزمة، المنفذ، أسماء الملفات، شكل المجلدات، أي مكتبة أو أداة. قسم "## ناقص" للحاجات اللي العميل بس يعرفها (النطاق، الأولويات، مين المستخدم، بيانات حقيقية)، وممنوع تحط فيه قرار تقني انت تقدر تحسمه.`

const planSystem = `حوّل المواصفات دي لخطة تنفيذ مفصلة بصيغة Markdown بالعربي (وكلمات تقنية إنجليزي).
الشكل: عناوين "# المرحلة ..." ثم "## خطوة ..." وتحتها نقاط مرقمة. كل نقطة: عمل واحد صغير ومحدد قابل للتنفيذ في ملف أو اتنين، ومعاها معيار القبول في نفس السطر.
ابدأ بهيكل المشروع، وبعدين كل ميزة بالترتيب مع اختباراتها. ممنوع نقطة عامة زي "اعمل الباقي". كل سطر نقطة بيبدأ برقم.`

func (g *Gateway) okProject(w http.ResponseWriter, p string) bool {
	if !validProjectName(p) || g.Mem == nil {
		writeErr(w, 400, projectNameHint)
		return false
	}
	return true
}

func readJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return false
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v) != nil {
		writeErr(w, 400, "بيانات غلط")
		return false
	}
	return true
}

func (g *Gateway) chatHistory(project string, n int) []Msg {
	if !g.Mem.ready() {
		return nil
	}

	rows, err := g.Mem.DB.Query(`SELECT who,text FROM (SELECT id,who,text FROM chat_msgs WHERE project=? ORDER BY id DESC LIMIT ?) ORDER BY id`, project, n)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Msg
	for rows.Next() {
		var who, text string
		rows.Scan(&who, &text)
		role := "user"
		if who == "company" {
			role = "assistant"
		}
		out = append(out, Msg{role, text})
	}
	return out
}

func (g *Gateway) addChat(project, who, text string) {
	g.addChatTrunc(project, who, text, "")
}

// addChatTrunc: نفس addChat، ومعاها سبب القطع لما الرد يكون ناقص.
// سبب فاضي = الرد كامل. السبب بيتحفظ مع الرسالة عشان السطر يفضل ظاهر
// لما الشات يترسم تاني، مش بس في اللحظة اللي وصل فيها.
func (g *Gateway) addChatTrunc(project, who, text, trunc string) {
	if !g.Mem.ready() {
		return
	}

	g.Mem.DB.Exec(`INSERT INTO chat_msgs(project,ts,who,text,trunc) VALUES(?,?,?,?,?)`,
		project, time.Now().Format(time.RFC3339), who, text, trunc)
}

// truncNote: الجملة اللي بتتعرض للمستخدم تحت الرد الناقص.
func truncNote(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "length", "max_tokens":
		return "الرد ناقص — الموديل وقف عند سقف التوكنز (max_tokens)، والباقي ماجاش."
	case "":
		return ""
	default:
		return "الرد ناقص — الموديل وقف قبل ما يكمّل (" + reason + ")."
	}
}

func (g *Gateway) registerCompany(mux *http.ServeMux) {
	e := func() *Engine { return g.engine() }
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		ents, _ := os.ReadDir(filepath.Join(g.P.Root, "projects"))
		type pr struct {
			Name     string `json:"name"`
			Accepted int    `json:"accepted"`
			Total    int    `json:"total"`
			Status   string `json:"status"`
			Spec     bool   `json:"spec"`
			Approved bool   `json:"approved"`
		}
		out := []pr{}
		for _, d := range ents {
			if !d.IsDir() || !validProjectName(d.Name()) {
				continue
			}
			if strings.HasPrefix(d.Name(), "selftest-") {
				continue // internal self-test runs stay on disk but never appear in the UI
			}
			p := pr{Name: d.Name()}
			p.Accepted, p.Total, _ = g.Mem.Progress(d.Name())
			p.Status = e().State(d.Name()).Status
			if sp, err := os.ReadFile(filepath.Join(g.P.Root, "projects", d.Name(), "SPEC.md")); err == nil {
				p.Spec, p.Approved = true, specApproved(filepath.Join(g.P.Root, "projects", d.Name()), sp)
			}
			out = append(out, p)
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/projects/create", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Name) {
			return
		}
		os.MkdirAll(filepath.Join(g.P.Root, "projects", in.Name), 0o755)
		jsonOut(w, map[string]string{"ok": "اتعمل"})
	})
	mux.HandleFunc("/api/chat/history", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		jsonOut(w, g.chatHistoryRows(p))
	})
	g.registerChatStream(mux)
	mux.HandleFunc("/api/chat/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Project, Text string
			Atts          []chat2Att
		}
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		startAt := time.Now()
		in.Text = strings.TrimSpace(in.Text)
		if in.Text == "" && len(in.Atts) == 0 {
			writeErr(w, 400, "اكتب حاجة أو ارفع ملف")
			return
		}
		var ctxAdd []string
		for _, a := range in.Atts {
			p := filepath.Join(g.uploadsDir(), filepath.Base(a.ID))
			if isTextFile(a.Name) && a.Size < 512<<10 {
				if b, err := os.ReadFile(p); err == nil {
					ctxAdd = append(ctxAdd, "ملف مرفوع "+a.Name+":\n```\n"+string(b)+"\n```")
					continue
				}
			}
			ctxAdd = append(ctxAdd, "ملف مرفوع: "+a.Name)
		}
		displayText := in.Text
		if len(in.Atts) > 0 {
			var names []string
			for _, a := range in.Atts {
				names = append(names, a.Name)
			}
			displayText = in.Text + "\n📎 " + strings.Join(names, "، ")
		}
		modelText := in.Text
		if len(ctxAdd) > 0 {
			modelText = strings.Join(ctxAdd, "\n\n") + "\n\n" + in.Text
		}
		os.MkdirAll(filepath.Join(g.P.Root, "projects", in.Project), 0o755)
		g.addChat(in.Project, "user", displayText)
		msgs := append([]Msg{{"system", interviewerSystem}}, g.chatHistory(in.Project, 30)...)
		if len(msgs) > 1 {
			msgs[len(msgs)-1].Content = modelText // the model sees file contents; history keeps the readable version
		}
		if sc := skillContext(in.Text); sc != "" { // built-in capability modules: the engine answers from within
			msgs = append(msgs, Msg{"system", sc})
		}
		if lib := g.skillsInject(in.Text, "project:"+in.Project); lib != "" { // library skills, matched and budgeted
			msgs = append(msgs, Msg{"system", lib})
		}
		if lc := libContext(in.Text, 3); lc != "" { // embedded knowledge base backs the skills with facts
			msgs = append(msgs, Msg{"system", lc})
		}
		if g.simpleModeOn() {
			msgs = append(msgs, Msg{"system", simpleModeSystem})
		}
		if les := g.lessonsBeforeStep(); les != "" { // 5: الدروس المفتوحة بتتقرا قبل كل خطوة
			msgs = append(msgs, Msg{"system", les})
		}
		// numbers in the log: how long our side took before the model, and how long the model
		// took. Without the split, "the program is slow" is a guess.
		preMs := time.Since(startAt).Milliseconds()
		chars := 0
		for _, m := range msgs {
			chars += len(m.Content)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		modelStart := time.Now()
		// 156: صندوق اسم المزود البديل مربوط بالطلب ده لوحده
		vctx, vbox := withViaBox(ctx)
		// z273: صندوق سبب القطع لنفس الطلب، بيتقرا بعد الرد.
		vctx, tbox := withTruncBox(vctx)
		txt, model, err := e().llm(vctx, "auto", in.Project, msgs)
		via := viaOf(vbox) // فاضي لو مفيش فشل لمزود المستخدم
		modelMs := time.Since(modelStart).Milliseconds()
		timing := chatTiming{Path: "/api/chat/send", Project: in.Project, Model: model, Msgs: len(msgs),
			Chars: chars, PreMs: preMs, ModelMs: modelMs, TotalMs: time.Since(startAt).Milliseconds(), Result: "ok"}
		if err != nil {
			timing.Result = "error"
			timing.Note = err.Error()
			g.logChat(timing)
			// the failure must be visible in the chat itself, not vanish:
			// a silent send reads exactly like "the program doesn't work"
			g.addChat(in.Project, "company", "⚠ "+err.Error())
			writeErr(w, 503, err.Error())
			return
		}
		g.logChat(timing)
		// 154: جملة واحدة تحت الرد لما يكون جه من مزود بديل بعد فشل مزود المستخدم
		if via != "" {
			txt += "\n\nالرد ده جه من مزود بديل (" + via + ")."
		}
		// z273: رد مقطوع مايتحفظش ولا يتعرض كأنه كامل.
		trunc := truncOf(tbox)
		g.addChatTrunc(in.Project, "company", txt, trunc)
		// 46: the company speaks up while it answers, and every hint it says has a trace
		hints := chatHints(filepath.Join(g.P.Root, "projects", in.Project), in.Text, txt)
		out := map[string]any{"reply": txt, "model": model, "hints": hints}
		if strings.TrimSpace(trunc) != "" {
			out["truncated"] = true
			out["truncated_reason"] = trunc
			out["truncated_note"] = truncNote(trunc)
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/spec/get", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		dir := filepath.Join(g.P.Root, "projects", p)
		b, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
		jsonOut(w, map[string]any{"spec": string(b), "exists": err == nil, "approved": err == nil && specApproved(dir, b)})
	})
	mux.HandleFunc("/api/spec/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Project string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		h := g.chatHistory(in.Project, 60)
		if len(h) == 0 {
			writeErr(w, 400, "كلّم الشركة عن الفكرة الأول")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		gaps := specInputGaps(h)
		txt, _, err := e().llm(ctx, "auto", in.Project, append([]Msg{{"system", specSystem}}, h...))
		if err != nil {
			writeErr(w, 503, err.Error())
			return
		}
		if why := specShape(txt); why != "" { // chat is never saved as the spec
			writeErr(w, 422, "مقدرتش أطلع مواصفات: "+why+". كمّل الكلام مع الشركة وجرّب تاني")
			return
		}
		dir := filepath.Join(g.P.Root, "projects", in.Project)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "SPEC.md"), []byte(txt), 0o644)
		os.Remove(filepath.Join(dir, ".spec-approved"))
		open := specOpenQuestions(txt)
		out := map[string]any{"spec": txt, "incomplete": len(gaps) > 0 || len(open) > 0}
		if len(gaps) > 0 {
			out["gaps"] = gaps
		}
		if len(open) > 0 {
			out["open_questions"] = open
		}
		if len(gaps) > 0 || len(open) > 0 {
			out["note"] = "المواصفات اتكتبت من كلام ناقص: راجع الافتراضات والأسئلة المفتوحة قبل ما توافق عليها"
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/spec/approve", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Project string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		dir := filepath.Join(g.P.Root, "projects", in.Project)
		b, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
		if err != nil {
			writeErr(w, 400, "مفيش مواصفات")
			return
		}
		os.WriteFile(filepath.Join(dir, ".spec-approved"), []byte(specHash(b)), 0o644)
		g.logDecision("spec", "اتوافق على مواصفات "+in.Project, "موافقة المستخدم من صفحة المواصفات")
		jsonOut(w, map[string]string{"ok": "المواصفات اتوافق عليها"})
	})
	mux.HandleFunc("/api/plan/generate", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Project string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		dir := filepath.Join(g.P.Root, "projects", in.Project)
		spec, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
		if err != nil || !specApproved(dir, spec) {
			// 35: الخطوة الجاية كانت «راجع المدخلات» وهي مش السبب. السبب: مفيش موافقة.
			writeErr(w, 400, "لازم المواصفات تتوافق عليها الأول — الخطوة الجاية: افتح صفحة المواصفات ودوس «موافقة على المواصفات ✓»، وبعدها ولّد الخطة")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		cap, headroom, known := g.planCap(in.Project, string(spec))
		if cap < 1 {
			writeErr(w, 429, "الطلبات المتبقية النهاردة ("+strconv.Itoa(headroom)+") مش كفاية حتى لخطة صغيرة. استنى تجديد الحد أو زوّده وجرّب تاني")
			return
		}
		txt, items, tries, why, err := g.generatePlan(ctx, e(), in.Project, string(spec), cap)
		if err != nil {
			// 35: رسالة واحدة للسبب، والسبب نفسه بيقول مزوده وخطوته الجاية.
			writeErr(w, 503, "توليد الخطة فشل. "+err.Error())
			return
		}
		if why != "" { // not a plan, or too long: nothing is imported, the reply is kept for the owner to read
			planWriteRejected(g, dir, txt)
			writeErr(w, 422, "الخطة اترفضت بعد "+arPlural(tries, "محاولة", "محاولتين", "محاولات")+": "+why+". محفوظة في PLAN.rejected.md ومفيش حاجة اتضافت للخطة الحالية. الخطوة الجاية: افتح PLAN.rejected.md وراجع السبب، أو ولّد الخطة تاني")
			return
		}
		os.WriteFile(filepath.Join(dir, "PLAN.md"), []byte(txt), 0o644)
		a, k, c, err := g.Mem.ImportPlan(in.Project, txt)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		est := items * planReqPerItem
		out := map[string]any{"added": a, "kept": k, "changed": c, "items": items, "cap": cap, "estimated_requests": est, "attempts": tries}
		if known {
			out["requests_left_today"] = headroom
			out["covers_today"] = est+planOverhead <= headroom
		} else {
			out["requests_left_today"] = nil
			out["note"] = "مفيش حد يومي متسجل (لا للمزودين ولا للمشروع): الحساب ده تقدير بس"
		}
		jsonOut(w, out)
		return
	})
	run := func(fn func(p string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Project string }
			if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
				return
			}
			if err := fn(in.Project); err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			jsonOut(w, map[string]string{"ok": "تمام"})
		}
	}
	mux.HandleFunc("/api/run/preflight", g.handleRunPreflight)
	mux.HandleFunc("/api/run/start", run(func(p string) error { return e().Start(p) }))
	mux.HandleFunc("/api/run/pause", run(func(p string) error { e().Pause(p, true); return nil }))
	mux.HandleFunc("/api/run/resume", run(func(p string) error { e().Pause(p, false); return nil }))
	mux.HandleFunc("/api/run/stop", run(func(p string) error { e().Stop(p); return nil }))
	// preview the next item without writing anything (معاينة قبل الكتابة)
	mux.HandleFunc("/api/run/dry", g.handleRunDry)
	mux.HandleFunc("/api/run/stopall", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeErr(w, 405, "POST only")
			return
		}
		e().StopAll()
		jsonOut(w, map[string]string{"ok": "وقفنا كل حاجة وحفظنا مكاننا"})
	})
	mux.HandleFunc("/api/run/state", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		a, t, _ := g.Mem.Progress(p)
		out := map[string]any{"state": e().State(p), "accepted": a, "total": t}
		// 175: الواجهة لازم تقدر تفرّق بين «الباك-إند حي ومفيش تشغيل» و«الباك-إند مش بيرد».
		// النبضة دي بتقول الـpid وآخر وقت كتب فيه، فأي رد فاضي يبقى له معنى.
		out["backend"] = g.currentBeat()
		if was, ok := e().ResumedInfo(p); ok { // continued by itself after a restart
			out["resumed_from"] = was
			out["resumed_note"] = "كمّلنا لوحدنا بعد إعادة التشغيل من غير ما تضغط Start"
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/run/events", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		g.runEventsJSON(w, p, after)
	})
	mux.HandleFunc("/api/run/files", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		dir := filepath.Join(g.P.Root, "projects", p)
		out := []string{}
		filepath.WalkDir(dir, func(fp string, d os.DirEntry, err error) error {
			if d != nil && scLinkType(d.Type()) { // never read through a symlink or junction
				return nil
			}
			if err != nil {
				return nil
			}
			if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if !d.IsDir() && len(out) < 400 {
				rel, _ := filepath.Rel(dir, fp)
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
		sort.Strings(out)
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/run/file", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		full, err := safeJoin(filepath.Join(g.P.Root, "projects", p), r.URL.Query().Get("path"))
		if err != nil || strings.Contains(r.URL.Query().Get("path"), ".git/") {
			writeErr(w, 400, "مسار غير مسموح")
			return
		}
		txt, err := ReadReadable(full, 1<<20)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte(txt))
	})
	mux.HandleFunc("/api/edit", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Project, Text, Target string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		t := strings.TrimSpace(in.Text)
		if t == "" {
			writeErr(w, 400, "اكتب التعديل")
			return
		}
		if in.Target != "" {
			t = "تعديل على العنصر في المعاينة (" + trunc(in.Target, 400) + "): " + t
		} else {
			t = "تعديل مطلوب: " + t
		}
		n, err := g.Mem.AppendItem(in.Project, "تعديلات من Mo", t)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		g.engine().emit(in.Project, "info", "Mo", "", n, "طلب تعديل اتضاف كنقطة "+strconv.Itoa(n)+": "+trunc(t, 200))
		jsonOut(w, map[string]any{"item": n})
	})
	mux.HandleFunc("/api/lessons", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" { // 5: سجّل خطأ، أو اقفل درس بتست رجوع
			var in struct {
				What, Rule string
				Close      int64
				Test       string
			}
			if !readJSONBody(w, r, &in) {
				return
			}
			if in.Close > 0 {
				if err := g.closeLessonRow(in.Close, in.Test); err != nil {
					writeErr(w, 422, err.Error())
					return
				}
				jsonOut(w, map[string]any{"ok": true, "closed": in.Close, "test": in.Test})
				return
			}
			id, err := g.addLessonRow(in.What, in.Rule)
			if err != nil {
				writeErr(w, 422, err.Error())
				return
			}
			jsonOut(w, map[string]any{"ok": true, "id": id})
			return
		}
		l, err := g.Mem.Lessons(100)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, l)
	})
	mux.HandleFunc("/api/errors", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		if !g.okProject(w, p) {
			return
		}
		rows, _ := g.Mem.DB.Query(`SELECT ts,role,text,kind FROM events WHERE project=? AND kind IN ('error','blocked','limit') ORDER BY id DESC LIMIT 100`, p)
		out := []map[string]string{}
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var a, b, c, k string
				rows.Scan(&a, &b, &c, &k)
				out = append(out, map[string]string{"ts": a, "role": b, "text": c, "kind": k})
			}
		}
		jsonOut(w, out)
	})
	mux.HandleFunc("/api/rules/get", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("project")
		LoadRules(g.P.Root, "") // creates core rules on first use
		path := filepath.Join(g.P.Root, "config", "rules", "core-rules.md")
		if r.URL.Query().Get("scope") == "project" {
			if !g.okProject(w, p) {
				return
			}
			path = filepath.Join(g.P.Root, "projects", p, "rules.md")
		}
		b, _ := os.ReadFile(path)
		jsonOut(w, map[string]string{"text": string(b)})
	})
	mux.HandleFunc("/api/rules/set", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Scope, Project, Text string }
		if !readJSONBody(w, r, &in) {
			return
		}
		path := filepath.Join(g.P.Root, "config", "rules", "core-rules.md")
		if in.Scope == "project" {
			if !g.okProject(w, in.Project) {
				return
			}
			os.MkdirAll(filepath.Join(g.P.Root, "projects", in.Project), 0o755)
			path = filepath.Join(g.P.Root, "projects", in.Project, "rules.md")
		}
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(in.Text), 0o644); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		scope := in.Scope
		if scope == "project" {
			scope = "مشروع " + in.Project
		} else {
			scope = "أساسية"
		}
		g.logDecision("rules", "تحديث قواعد "+scope, "تعديل المستخدم من صفحة القواعد")
		jsonOut(w, map[string]string{"ok": "اتحفظت"})
	})
	mux.HandleFunc("/preview/", g.handlePreview)
}

// handlePreview serves a project's files for the live preview. HTML gets a small picker script
// so Mo can click an element and describe the change.
func (g *Gateway) handlePreview(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/preview/"), "/", 2)
	if len(parts) == 0 || !validProjectName(parts[0]) {
		http.NotFound(w, r)
		return
	}
	rel := "index.html"
	if len(parts) == 2 && parts[1] != "" {
		rel = parts[1]
	}
	if strings.HasPrefix(filepath.Base(rel), ".") || strings.Contains(rel, ".git/") || strings.HasPrefix(rel, "data/") {
		http.NotFound(w, r)
		return
	}
	full, err := safeJoin(filepath.Join(g.P.Root, "projects", parts[0]), rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(full)))
	if ct == "" {
		ct = "application/octet-stream"
	}
	if g.Mem != nil { // real local analytics for the marketing module
		kind := "file"
		if strings.HasPrefix(ct, "text/html") {
			kind = "page"
		}
		mem := g.Mem
		g.async(func() { mem.LogView(parts[0], rel, kind) })
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(ct, "text/html") {
		s := string(b)
		extra := pickerScript + g.beaconScript(parts[0])
		if i := strings.LastIndex(strings.ToLower(s), "</body>"); i >= 0 {
			s = s[:i] + extra + s[i:]
		} else {
			s += extra
		}
		b = []byte(s)
	}
	w.Write(b)
}

const pickerScript = `<script>(function(){var on=false;function sel(e){if(e.id)return e.tagName.toLowerCase()+'#'+e.id;var p=[],n=e;while(n&&n.nodeType==1&&n!==document.body){var i=1,s=n;while((s=s.previousElementSibling))if(s.tagName==n.tagName)i++;p.unshift(n.tagName.toLowerCase()+':nth-of-type('+i+')');n=n.parentElement}return 'body > '+p.join(' > ')}
window.addEventListener('message',function(m){if(m.data&&m.data.pick!==undefined){on=!!m.data.pick;document.body.style.cursor=on?'crosshair':''}});
document.addEventListener('mouseover',function(e){if(on)e.target.style.outline='2px solid #f59e0b'},true);
document.addEventListener('mouseout',function(e){if(on)e.target.style.outline=''},true);
document.addEventListener('click',function(e){if(!on)return;e.preventDefault();e.stopPropagation();var t=e.target;t.style.outline='';parent.postMessage({picked:{selector:sel(t),text:(t.innerText||'').slice(0,80),html:t.outerHTML.slice(0,300),page:location.pathname}},'*')},true)})()</script>`

// chatHistoryRows is the chat transcript of one project, oldest first.
// Each row carries its own row id: the window needs it to branch the chat
// "up to this message", and the id is what /api/chat/branch accepts as up_to.
// The old keys (who/text/ts) are untouched; id is an added field.
func (g *Gateway) chatHistoryRows(project string) []map[string]any {
	out := []map[string]any{}
	rows, err := g.Mem.DB.Query(`SELECT id,who,text,ts,COALESCE(trunc,'') FROM chat_msgs WHERE project=? ORDER BY id`, project)
	if err != nil || rows == nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var who, text, ts, trunc string
		if rows.Scan(&id, &who, &text, &ts, &trunc) != nil {
			continue
		}
		row := map[string]any{"id": id, "who": who, "text": text, "ts": ts}
		// z273: الرد المقطوع بيوصل للشاشة معلّم، مش كأنه كامل.
		if strings.TrimSpace(trunc) != "" {
			row["truncated"] = true
			row["trunc_reason"] = trunc
			row["trunc_note"] = truncNote(trunc)
		}
		out = append(out, row)
	}
	return out
}

// runEventsJSON answers /api/run/events. 175: a closed store used to answer an
// empty array, which the screen read as "the run left no trace". A closed store is
// now a 503 with a sentence, so empty always means empty.
func (g *Gateway) runEventsJSON(w http.ResponseWriter, project string, after int64) {
	if !g.Mem.ready() {
		writeErr(w, 503, "قاعدة البيانات مش مفتوحة — الأحداث مش متاحة دلوقتي، والباك-إند لسه شغال")
		return
	}
	ev, err := g.engine().Events(project, after, 300)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	jsonOut(w, ev)
}
