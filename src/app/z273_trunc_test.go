package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// z273: الرد المقطوع لازم يبان مقطوع. قبل كده finish_reason كان بيتقرا في
// livecheck بس، والشات كان بيتعامل مع أي رد كأنه كامل: يتعرض ويتحفظ ويتقرا
// كأن الموديل خلص كلامه. الاختبارات دي بتشغّل المزود الحقيقي (httptest) وبتتأكد
// من 3 حاجات: الرد نفسه بيقول إنه مقطوع، التاريخ بيرجّع العلامة، والصف في
// الداتابيز متخزن بسببه. والرد الكامل لازم يفضل من غير أي علامة.

// z273Gateway: بوابة بمزود واحد بيضرب على السيرفر الوهمي اللي في التست.
func z273Gateway(t *testing.T, up *httptest.Server) *Gateway {
	t.Helper()
	g := testGW(t)
	g.Mem = openTestStore(t, g.P.Root)
	setup(g,
		[]Provider{{ID: "p1", BaseURL: up.URL, Enabled: true, LimitScope: "model", RotateAccounts: true}},
		[]Account{{ID: "a1", Provider: "p1", Label: "A", Key: "K", Enabled: true}},
		map[string][]string{"p1": {"deepseek-v3"}})
	return g
}

// z273StoredTrunc بيرجّع سبب القطع المخزّن لآخر رسالة شركة في المشروع.
func z273StoredTrunc(t *testing.T, g *Gateway, project string) (string, string) {
	t.Helper()
	var trunc, text string
	err := g.Mem.DB.QueryRow(`SELECT COALESCE(trunc,''), text FROM chat_msgs WHERE project=? AND who='company' ORDER BY id DESC LIMIT 1`, project).Scan(&trunc, &text)
	if err != nil {
		t.Fatalf("مفيش رسالة شركة متخزنة في %s: %v", project, err)
	}
	return trunc, text
}

// z273ChatSend بيسأل الشات وياخد JSON الرد.
func z273ChatSend(t *testing.T, g *Gateway, project string) map[string]any {
	t.Helper()
	w := call(g, "/api/chat/send", map[string]string{"project": project, "text": "اشرح الخطة"})
	if w.Code != 200 {
		t.Fatalf("chat/send رجع %d: %s", w.Code, w.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("رد مش JSON: %v %s", err, w.Body.String())
	}
	return out
}

// z273History بيرجّع رسايل المشروع من /api/chat/history.
func z273History(t *testing.T, g *Gateway, project string) []map[string]any {
	t.Helper()
	w := getPath(g, "/api/chat/history?project="+project)
	if w.Code != 200 {
		t.Fatalf("history رجع %d: %s", w.Code, w.Body.String())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatalf("history مش JSON: %v %s", err, w.Body.String())
	}
	return rows
}

// الرد اللي وقف عند سقف التوكنز: لازم يتحفظ ويتعرض إنه ناقص، في مسار
// /api/chat/send وفي التاريخ، والنص نفسه يفضل زي ما الموديل كتبه (العلامة
// مش بتلزق في نص الرد).
func TestZ273TruncatedReplyIsMarkedNotShownAsComplete(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v3",
			"choices": []any{map[string]any{
				"message":       map[string]string{"role": "assistant", "content": "أول نقطة في الخطة"},
				"finish_reason": "length",
			}},
		})
	}))
	defer up.Close()
	g := z273Gateway(t, up)

	out := z273ChatSend(t, g, "p273a")
	if out["truncated"] != true {
		t.Fatalf("رد مقطوع اتعرض كامل: %v", out)
	}
	if got, _ := out["truncated_reason"].(string); got != "length" {
		t.Fatalf("سبب القطع غلط: %q في %v", got, out)
	}
	note, _ := out["truncated_note"].(string)
	if !strings.Contains(note, "ناقص") {
		t.Fatalf("مفيش سطر واضح بيقول إن الرد ناقص: %q", note)
	}
	// النص نفسه مافيهوش العلامة: العلامة بتتعرض جانب الرد، مش بتتلزق فيه
	if reply, _ := out["reply"].(string); strings.Contains(reply, "ناقص") {
		t.Fatalf("العلامة اتلزقت في نص الرد: %q", reply)
	}

	// التاريخ: نفس العلامة، عشان السطر يفضل ظاهر لما الشات يترسم تاني
	rows := z273History(t, g, "p273a")
	last := rows[len(rows)-1]
	if last["who"] != "company" {
		t.Fatalf("آخر رسالة مش من الشركة: %v", last)
	}
	if last["truncated"] != true {
		t.Fatalf("التاريخ رجّع الرد المقطوع كامل: %v", last)
	}
	if got, _ := last["trunc_reason"].(string); got != "length" {
		t.Fatalf("سبب القطع في التاريخ غلط: %q", got)
	}
	if got, _ := last["trunc_note"].(string); !strings.Contains(got, "ناقص") {
		t.Fatalf("سطر القطع مش في التاريخ: %q", got)
	}

	// الداتابيز: السبب متخزن مع الرسالة، مش حالة في الذاكرة
	trunc, _ := z273StoredTrunc(t, g, "p273a")
	if trunc != "length" {
		t.Fatalf("السبب مش متخزن مع الرسالة: %q", trunc)
	}
}

// الرد الكامل: مفيش أي علامة في الرد ولا في التاريخ ولا في الداتابيز.
func TestZ273CompleteReplyCarriesNoTruncationMark(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model": "deepseek-v3",
			"choices": []any{map[string]any{
				"message":       map[string]string{"role": "assistant", "content": "الخطة كاملة"},
				"finish_reason": "stop",
			}},
		})
	}))
	defer up.Close()
	g := z273Gateway(t, up)

	out := z273ChatSend(t, g, "p273b")
	if _, ok := out["truncated"]; ok {
		t.Fatalf("رد كامل اتعلّم إنه مقطوع: %v", out)
	}
	rows := z273History(t, g, "p273b")
	for _, r := range rows {
		if _, ok := r["truncated"]; ok {
			t.Fatalf("التاريخ علّم رسالة كاملة: %v", r)
		}
	}
	if trunc, _ := z273StoredTrunc(t, g, "p273b"); trunc != "" {
		t.Fatalf("سبب قطع متخزن لرد كامل: %q", trunc)
	}
}

// مسار الستريم: نفس الحكم. السبب بييجي في آخر جزء من المزود، والسيرفر لازم
// يبعته في حدث النهاية ويحفظه مع الرسالة.
func TestZ273StreamedTruncatedReplyIsMarked(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"deepseek-v3"}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"stream":true`) {
			t.Errorf("الطلب مش متدفق: %s", string(b))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"أول نقطة\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer up.Close()
	g := z273Gateway(t, up)
	mux := http.NewServeMux()
	g.registerChatStream(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/chat/stream",
		strings.NewReader(`{"Project":"p273c","Text":"اشرح الخطة"}`)))
	body := rec.Body.String()
	i := strings.Index(body, "event: done")
	if i < 0 {
		t.Fatalf("مفيش حدث نهاية في الستريم: %q", body)
	}
	done := body[i:]
	if !strings.Contains(done, `"truncated":true`) {
		t.Fatalf("حدث النهاية ماقالش إن الرد مقطوع: %q", done)
	}
	if !strings.Contains(done, `"truncated_reason":"length"`) {
		t.Fatalf("حدث النهاية ماقالش سبب القطع: %q", done)
	}
	if !strings.Contains(done, "ناقص") {
		t.Fatalf("حدث النهاية مافيهوش سطر واضح: %q", done)
	}
	trunc, _ := z273StoredTrunc(t, g, "p273c")
	if trunc != "length" {
		t.Fatalf("السبب مش متخزن من مسار الستريم: %q", trunc)
	}
}
