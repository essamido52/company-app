package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
)

// D03: الشات بيستقبل الرد على أجزاء بدل ما الشاشة تفضل فاضية لحد ما الرد يكتمل.
//
// المسار ده بيبني نفس رسايل /api/chat/send، وبيخلي البوابة تبعته للمزود بوضع
// stream، فالرد بيعدّي للمستخدم وهو نازل. وفي الآخر بيتجمع ويتحفظ في محادثة
// المشروع، فالسجل بيفضل زي ما هو.

type streamTap struct {
	http.ResponseWriter
	buf bytes.Buffer
}

func (s *streamTap) Write(p []byte) (int, error) {
	s.buf.Write(p)
	return s.ResponseWriter.Write(p)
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
		g.addChat(in.Project, "user", in.Text)
		msgs := append([]Msg{{"system", interviewerSystem}}, g.chatHistory(in.Project, 30)...)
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
		b, _ := json.Marshal(body)
		ctx, cancel := context.WithTimeout(r.Context(), 280*time.Second)
		defer cancel()
		req := httptest.NewRequest("POST", "http://127.0.0.1/v1/chat/completions", bytes.NewReader(b)).WithContext(ctx)
		req.Header.Set("X-Project", in.Project)
		tap := &streamTap{ResponseWriter: w}
		g.Proxy(tap, req)
		reply := strings.TrimSpace(assembleOpenAIStream(tap.buf.Bytes()))
		// 154: مزود المستخدم فشل ومزود بديل رد — السطر ده بيقولها مرة واحدة
		if from := strings.TrimSpace(tap.Header().Get("X-Zaynox-Fallback-From")); from != "" {
			if via := strings.TrimSpace(tap.Header().Get("X-Gateway-Provider")); via != "" {
				reply += "\n\nالرد ده جه من مزود بديل (" + via + ")."
			}
		}
		if reply == "" {
			// الرد مكتملش: السبب بيتقال في المحادثة زي مسار الإرسال العادي
			msg := strings.TrimSpace(tap.buf.String())
			if msg == "" {
				msg = "مفيش رد من السيرفر — جرّب تاني."
			}
			g.addChat(in.Project, "company", "⚠ "+msg)
			fmt.Fprintf(w, "\nevent: error\ndata: %s\n\n", mustJSON(map[string]string{"error": msg}))
			return
		}
		g.addChat(in.Project, "company", reply)
		hints := chatHints(g.P.Root+"/projects/"+in.Project, in.Text, reply)
		fmt.Fprintf(w, "\nevent: done\ndata: %s\n\n", mustJSON(map[string]any{"reply": reply, "hints": hints}))
	})
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
