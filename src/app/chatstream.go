package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

// D03: الشات بيستقبل الرد على أجزاء بدل ما الشاشة تفضل فاضية لحد ما الرد يكتمل.
//
// المسار ده بيبني نفس رسايل /api/chat/send، وبيخلي البوابة تبعته للمزود بوضع
// stream، فالرد بيعدّي للمستخدم وهو نازل. وفي الآخر بيتجمع ويتحفظ في محادثة
// المشروع، فالسجل بيفضل زي ما هو.

type streamTap struct {
	http.ResponseWriter
	buf     bytes.Buffer
	status  int
	hold    bool
	mark    time.Time // when the handler started, for the timing line
	firstMs int64     // when the first piece of the reply was written to the client
	lastMs  int64
}

func (s *streamTap) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	if code != 200 {
		// 156: رد الخطأ مش نص للمستخدم. بنمسكه هنا بدل ما يتبعت جوه الستريم،
		// وبعدين بنحوّله لحدث خطأ واحد نضيف. قبل كده جسم الـ503 الخام كان
		// بيوصل للشاشة كفقاعة فيها JSON.
		s.hold = true
		return
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *streamTap) Write(p []byte) (int, error) {
	if !s.mark.IsZero() && len(p) > 0 {
		if s.firstMs == 0 {
			s.firstMs = time.Since(s.mark).Milliseconds()
		}
		s.lastMs = time.Since(s.mark).Milliseconds()
	}
	s.buf.Write(p)
	if s.hold {
		return len(p), nil
	}
	return s.ResponseWriter.Write(p)
}

// proxyErrMessage بيطلّع نص الخطأ النضيف من جسم الرد، من غير أي JSON خام.
func proxyErrMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		if m := strings.TrimSpace(e.Error.Message); m != "" {
			return m
		}
	}
	return ""
}

func (s *streamTap) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// assembleOpenAIStream بيجمع النص من أجزاء المزود (كل سطر data: فيه دلتا).
func assembleOpenAIStream(b []byte) string {
	var out strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		d := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if d == "" || d == "[DONE]" {
			continue
		}
		var ch struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(d), &ch) != nil {
			continue
		}
		if len(ch.Choices) > 0 {
			out.WriteString(ch.Choices[0].Delta.Content)
		}
	}
	return out.String()
}

// streamFinishReason بيقرا آخر finish_reason من ستريم OpenAI SSE.
// بيرجّع "" لو كل الأجزاء من غير سبب (يعني الرد كامل).
func streamFinishReason(raw []byte) string {
	reason := ""
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ch struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(payload), &ch) != nil {
			continue
		}
		for _, c := range ch.Choices {
			if r := strings.TrimSpace(c.FinishReason); r != "" {
				reason = r
			}
		}
	}
	return reason
}

func (g *Gateway) registerChatStream(mux *http.ServeMux) {
	mux.HandleFunc("/api/chat/stream", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Project, Text string }
		if !readJSONBody(w, r, &in) || !g.okProject(w, in.Project) {
			return
		}
		in.Text = strings.TrimSpace(in.Text)
		if in.Text == "" {
			writeErr(w, 400, "اكتب حاجة الأول")
			return
		}
		// 165: the free provider makes the owner wait 46 s between replies (its documented
		// one-request-per-45-s rule), and the wait happens before the model is even called.
		// The owner saw 94 s, 19 s and 86 s on screen while the provider answered in 247 ms:
		// the time went into this queue, and nothing said so. The wait is now sent as its own
		// event before it starts, so the screen can name it.
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		r = r.WithContext(withPollWaitReporter(r.Context(), func(sec int, why string) {
			note := ""
			switch why {
			case "queue":
				note = "المزود المجاني بيسمح بطلب واحد في المرة، وفيه طلب تاني شغال عليه. مستنيين دورنا."
			default:
				if sec > 0 {
					note = "المزود المجاني بيسمح بطلب كل ٤٦ ثانية. فاضل " + strconv.Itoa(sec) + " ثانية وبنبعت."
				} else {
					note = "المزود المجاني بيسمح بطلب كل ٤٦ ثانية. مستنيين الفاصل."
				}
			}
			fmt.Fprintf(w, "data: %s\n\n", mustJSON(map[string]any{
				"wait": map[string]any{"sec": sec, "why": why, "note": note},
			}))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}))
		// 166: on the owner's Windows run the first message waited 91 s before the model
		// was called at all, with nothing in the call log. Each step between the button and
		// the provider is timed here, so the next run says which one it was instead of
		// leaving it to guesswork.
		t0 := time.Now()
		g.addChat(in.Project, "user", in.Text)
		t1 := time.Now()
		msgs := append([]Msg{{"system", interviewerSystem}}, g.chatHistory(in.Project, 30)...)
		t2 := time.Now()
		if len(msgs) > 1 {
			msgs[len(msgs)-1].Content = in.Text
		}
		if sc := skillContext(in.Text); sc != "" {
			msgs = append(msgs, Msg{"system", sc})
		}
		if lib := g.skillsInject(in.Text, "project:"+in.Project); lib != "" {
			msgs = append(msgs, Msg{"system", lib})
		}
		if lc := libContext(in.Text, 3); lc != "" {
			msgs = append(msgs, Msg{"system", lc})
		}
		if g.simpleModeOn() {
			msgs = append(msgs, Msg{"system", simpleModeSystem})
		}
		if les := g.lessonsBeforeStep(); les != "" {
			msgs = append(msgs, Msg{"system", les})
		}
		var wire []map[string]string
		for _, m := range msgs {
			wire = append(wire, map[string]string{"role": m.Role, "content": m.Content})
		}
		body := map[string]any{"model": "auto", "messages": wire, "stream": true}
		if mt := g.stepMaxTokens(); mt > 0 {
			body["max_tokens"] = mt
		}
		t3 := time.Now()
		g.updateLog(fmt.Sprintf("chat prep: db=%dms history=%dms context=%dms poll_inflight=%d total=%dms",
			t1.Sub(t0).Milliseconds(), t2.Sub(t1).Milliseconds(), t3.Sub(t2).Milliseconds(),
			pollInFlightNow(), time.Since(t0).Milliseconds()))
		b, _ := json.Marshal(body)
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)).WithContext(ctx)
		req.Header.Set("X-Project", in.Project)
		// 172: الرد بيوصل للواجهة بعد 83 ثانية والمحرك بيقول النداء 359 مللي. الأرقام
		// دي بتقول كل قفزة في الطريق: أول جزء اتكتب للعميل، آخر جزء، رجوع البروكسي،
		// وكتابة حدث النهاية — من غير أي تخمين.
		tap := &streamTap{ResponseWriter: w}
		tap.mark = time.Now()
		g.Proxy(tap, req)
		proxyDone := time.Since(t0)
		code := tap.status
		if code == 0 {
			code = 200
		}
		if code != 200 {
			// 156: الخطأ بيتبعت حدث واحد نضيف، وبيتحفظ في المحادثة بنفس النص.
			// جسم الرد الخام ما يوصلش للمستخدم أبدًا.
			msg := proxyErrMessage(tap.buf.Bytes())
			if msg == "" {
				msg = "مفيش رد من السيرفر — جرّب تاني."
			}
			g.addChat(in.Project, "company", "⚠ "+msg)
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprintf(w, "event: error\ndata: %s\n\n", mustJSON(map[string]string{"error": msg}))
			return
		}
		g.updateLog(fmt.Sprintf("chat stream: first_delta=%dms last_delta=%dms proxy=%dms bytes=%d",
			tap.firstMs, tap.lastMs, proxyDone.Milliseconds(), len(tap.buf.Bytes())))
		reply := strings.TrimSpace(assembleOpenAIStream(tap.buf.Bytes()))
		// 154/156: مزود المستخدم فشل ومزود بديل رد — السطر بيتبعت delta جوه الستريم
		// قبل الحدث الأخير، فالمستخدم يشوفه في نفس لحظة الرد مش بعد ما التوكنز تخلص.
		if from := strings.TrimSpace(tap.Header().Get("X-Zaynox-Fallback-From")); from != "" {
			if via := strings.TrimSpace(tap.Header().Get("X-Gateway-Provider")); via != "" {
				note := "\n\nالرد ده جه من مزود بديل (" + via + ")."
				fmt.Fprintf(w, "data: %s\n\n",
					mustJSON(map[string]any{"choices": []map[string]any{{"delta": map[string]string{"content": note}}}}))
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				reply += note
			}
		}
		if reply == "" {
			// 156: الرد مكتملش والمزود هو اللي مردش — نقول اسمه، وما نقولش إن
			// المحرك مش موجود وهو شغال.
			prov := strings.TrimSpace(tap.Header().Get("X-Gateway-Provider"))
			// 157: لو مفيش اسم مزود معروف مانقولش «المزود» من غير اسم
			msg := "مفيش مزود رد في الوقت المحدد. الخطوة الجاية: جرّب تاني، ولو اتكرر بدّل المزود من صفحة الموديلات."
			if prov != "" {
				msg = "المزود " + prov + " مردش في الوقت المحدد. الخطوة الجاية: جرّب تاني، ولو اتكرر بدّل المزود من صفحة الموديلات."
			}
			g.addChat(in.Project, "company", "⚠ "+msg)
			fmt.Fprintf(w, "\nevent: error\ndata: %s\n\n", mustJSON(map[string]string{"error": msg}))
			return
		}
		// z273: الرد المقطوع بيتحفظ معلّم، والواجهة بتستلم السبب في حدث النهاية.
		trunc := cutReason(streamFinishReason(tap.buf.Bytes()))
		g.addChatTrunc(in.Project, "company", reply, trunc)
		// 173: بناء الاقتراحات بيقرا ملفات المشروع، وعلى مشروع كبير (ويندوز) خد 83 ثانية
		// والرد كان جاهز ومبعت — بس الستريم فضل مفتوح لحد ما يخلص، فالواجهة مااعتبرتش
		// الرد خلص غير بعد 83 ثانية. الاقتراحات بقت بميزانية 1.5 ثانية: اللي يخلص
		// في الوقت ده بيتبعت، والباقي بيتساب — الرد نفسه مايستناش ملفات المشروع.
		hints := []chatHint{}
		_hdone := make(chan []chatHint, 1)
		go func() {
			defer func() { recover() }()
			_hdone <- currentChatHints(g.P.Root+"/projects/"+in.Project, in.Text, reply)
		}()
		select {
		case hints = <-_hdone:
		case <-time.After(1500 * time.Millisecond):
			g.updateLog("chat hints: skipped after 1500ms (the reply was already sent)")
		}
		done := map[string]any{"reply": reply, "hints": hints}
		if trunc != "" {
			done["truncated"] = true
			done["truncated_reason"] = trunc
			done["truncated_note"] = truncNote(trunc)
		}
		fmt.Fprintf(w, "\nevent: done\ndata: %s\n\n", mustJSON(done))
	})
}

// chatHintsFn is replaceable so a test can prove a slow suggestion pass never holds the
// reply: the owner waited 83 s for a reply the model had already answered.
var chatHintsFn = chatHints

// z250: chatHintsFn بيتقرأ من goroutine الاقتراحات وبيتغيّر في التستات، فبقى محمي
// بقفل: قراءة وكتابة عاديّة على متغيّر دالة من جوروتينين = race.
var chatHintsMu sync.RWMutex

func currentChatHints(dir, userText, reply string) []chatHint {
	chatHintsMu.RLock()
	fn := chatHintsFn
	chatHintsMu.RUnlock()
	return fn(dir, userText, reply)
}

// setChatHints replaces the suggestion pass (tests only) under the same lock.
func setChatHints(fn func(dir, userText, reply string) []chatHint) {
	chatHintsMu.Lock()
	chatHintsFn = fn
	chatHintsMu.Unlock()
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
