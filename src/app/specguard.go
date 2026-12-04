package app

// /api/spec/generate: a spec is written from what the owner actually said. When the talk is too
// thin to write one (the company only asked questions, or the owner has not answered yet) the
// answer says so plainly and lists what is missing, instead of a spec made of guesses. A reply
// that is chat and not a spec is never saved over SPEC.md.

import (
	"regexp"
	"strings"
)

const specOpenSection = "## ناقص"

// specInputGaps says what is missing from the conversation to write a real spec.
func specInputGaps(h []Msg) []string {
	var gaps []string
	userTurns, userChars := 0, 0
	for _, m := range h {
		if m.Role == "user" {
			userTurns++
			userChars += len([]rune(strings.TrimSpace(m.Content)))
		}
	}
	if userTurns == 0 {
		return []string{"العميل لسه ماقالش فكرته"}
	}
	if last := h[len(h)-1]; last.Role == "assistant" && strings.ContainsAny(last.Content, "?؟") {
		gaps = append(gaps, "آخر رسالة من الشركة أسئلة والعميل لسه مارد عليها")
	}
	if userChars < 120 {
		gaps = append(gaps, "كلام العميل قليل ("+itoa(userChars)+" حرف): مفيش تفاصيل تكفي لمعايير قبول")
	}
	return gaps
}

var specHeadRe = regexp.MustCompile(`(?m)^#{1,3}\s+\S`)

// specShape rejects a reply that is chat and not a spec.
func specShape(txt string) string {
	t := strings.TrimSpace(txt)
	switch {
	case t == "":
		return "الرد فاضي"
	case !specHeadRe.MatchString(t) && (len([]rune(t)) < 200 || planWaitingRe.MatchString(t)):
		return "الرد شات مش مواصفات (مفيهوش عناوين، ومش بيوصف الميزات)"
	}
	return ""
}

// specOpenQuestions pulls the "ناقص" section the model was told to write, if any.
func specOpenQuestions(txt string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(txt, "\n") {
		if headRe.MatchString(l) {
			in = strings.Contains(l, "ناقص") || strings.Contains(l, "أسئلة مفتوحة")
			continue
		}
		if in {
			if b := bulletRe.FindStringSubmatch(l); b != nil {
				out = append(out, b[1])
			}
		}
	}
	return out
}
