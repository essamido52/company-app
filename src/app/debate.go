package app

// D2: two-model debate. Model A proposes, model B criticises, a judge decides.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type sdTurn struct {
	Role  string `json:"role"` // proposer | critic | judge
	Model string `json:"model"`
	Text  string `json:"text"`
}

type sdDebateResult struct {
	Turns   []sdTurn `json:"turns"`
	Verdict string   `json:"verdict"`
}

func sdDebate(ctx context.Context, llm LLM, modelA, modelB, judge, topic string, rounds int) (sdDebateResult, error) {
	var res sdDebateResult
	if strings.TrimSpace(topic) == "" {
		return res, errors.New("اكتب الموضوع أو السؤال الأول")
	}
	if modelA == "" || modelB == "" {
		return res, errors.New("لازم تحدد موديلين")
	}
	if modelA == modelB {
		return res, errors.New("اختار موديلين مختلفين عشان النقاش يبقى مفيد")
	}
	if judge == "" {
		judge = modelA
	}
	if rounds < 1 {
		rounds = 1
	}
	if rounds > 3 {
		rounds = 3
	}
	var log strings.Builder
	add := func(role, model, text string) {
		res.Turns = append(res.Turns, sdTurn{role, model, text})
		fmt.Fprintf(&log, "[%s]\n%s\n\n", role, text)
	}
	text, used, err := llm(ctx, modelA, "", []Msg{{"system", "إنت المقترح. اقترح أفضل حل أو إجابة للموضوع بشكل واضح ومختصر."}, {"user", topic}})
	if err != nil {
		return res, err
	}
	add("proposer", used, text)
	for i := 0; i < rounds; i++ {
		crit, cm, err := llm(ctx, modelB, "", []Msg{{"system", "إنت الناقد. دوّر على نقط الضعف والأخطاء في المقترح واقترح تحسين محدد."}, {"user", "الموضوع:\n" + topic + "\n\nالنقاش لحد دلوقتي:\n" + log.String()}})
		if err != nil {
			return res, err
		}
		add("critic", cm, crit)
		if i == rounds-1 {
			break
		}
		rep, pm, err := llm(ctx, modelA, "", []Msg{{"system", "إنت المقترح. رد على النقد وعدّل مقترحك."}, {"user", "الموضوع:\n" + topic + "\n\nالنقاش لحد دلوقتي:\n" + log.String()}})
		if err != nil {
			return res, err
		}
		add("proposer", pm, rep)
	}
	v, jm, err := llm(ctx, judge, "", []Msg{{"system", "إنت الحكم. اقرا النقاش واكتب القرار النهائي: الإجابة الأفضل وسببها في فقرة قصيرة."}, {"user", "الموضوع:\n" + topic + "\n\nالنقاش:\n" + log.String()}})
	if err != nil {
		return res, err
	}
	add("judge", jm, v)
	res.Verdict = v
	return res, nil
}

func (g *Gateway) registerDebate(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/debate", func(w http.ResponseWriter, r *http.Request) {
		if !sdPost(w, r) {
			return
		}
		var in struct {
			ModelA string `json:"model_a"`
			ModelB string `json:"model_b"`
			Judge  string `json:"judge"`
			Topic  string `json:"topic"`
			Rounds int    `json:"rounds"`
		}
		if sdDecode(r, &in) != nil {
			writeErr(w, 400, "الطلب مش JSON سليم")
			return
		}
		res, err := sdDebate(r.Context(), g.chatLLM, in.ModelA, in.ModelB, in.Judge, in.Topic, in.Rounds)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]any{"ok": true, "result": res})
	})
}
