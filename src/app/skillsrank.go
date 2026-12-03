package app

// Stream B, items 1 and 2: skill suggestions and experience-based ordering.
//
// Two questions the owner actually asks:
//   - "أنهي مهارة مفروض أفعّلها؟"  -> /api/skills/suggestions ranks the skills that
//     are still off by how often their words show up in real task texts, plus what
//     the injection log says about them.
//   - "لما مهمة تطابق كذا مهارة، مين يتقدم؟" -> rankSkillCandidates orders the
//     candidates by match first, then by real experience: how many times the skill
//     was injected and whether the tasks it shaped worked out.
//
// Everything that decides an order is a pure function over plain slices, so the
// tests need no files and no network. The thin Gateway methods only read the real
// logs (data/skills_injected.jsonl, data/skillslog.jsonl, chat_msgs) and hand them in.

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// skillMatchWeight keeps matching honest: one extra point of match always beats
	// any amount of experience, so a skill that fits the task better is never pushed
	// down by a skill that happened to be injected a lot for other tasks.
	skillMatchWeight = 100

	skillSuggestionDefault = 8
	skillSuggestionMax     = 50
	skillTaskTextsMax      = 200
	skillInjectionLogMax   = 200
)

// skillExp is what the real logs say about one skill.
type skillExp struct {
	Name         string `json:"name"`
	Injections   int    `json:"injections"`
	Good         int    `json:"good"`
	Weak         int    `json:"weak"`
	LastInjected string `json:"last_injected,omitempty"`
}

func skillExpKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// skillExpTouch keeps the newest injection time, whatever order the log is in.
func skillExpTouch(e *skillExp, at string) {
	if strings.TrimSpace(at) == "" {
		return
	}
	if e.LastInjected == "" {
		e.LastInjected = at
		return
	}
	prev, errPrev := time.Parse(time.RFC3339, e.LastInjected)
	cur, errCur := time.Parse(time.RFC3339, at)
	if errPrev == nil && errCur == nil {
		if cur.After(prev) {
			e.LastInjected = at
		}
		return
	}
	if at > e.LastInjected {
		e.LastInjected = at
	}
}

// skillExpFrom folds the injection log and the outcome log into one record per
// skill. Pure: the two slices are the whole input.
//
// An outcome row counts only when its Skill field is the library skill name (the
// owner's /api/skills/log writes whatever he names, and /api/skills/derive writes
// task types), so a skill with no name-matched outcomes simply has no outcome data
// instead of inheriting someone else's.
func skillExpFrom(injected []skillsInjected, outcomes []skillEntry) map[string]skillExp {
	out := map[string]skillExp{}
	for _, rec := range injected {
		for _, n := range rec.Names {
			k := skillExpKey(n)
			if k == "" {
				continue
			}
			e := out[k]
			if e.Name == "" {
				e.Name = strings.TrimSpace(n)
			}
			e.Injections++
			skillExpTouch(&e, rec.Time)
			out[k] = e
		}
	}
	for _, o := range outcomes {
		k := skillExpKey(o.Skill)
		if k == "" {
			continue
		}
		e := out[k]
		if e.Name == "" {
			e.Name = strings.TrimSpace(o.Skill)
		}
		if o.Level == "weak" {
			e.Weak++
		} else {
			e.Good++
		}
		out[k] = e
	}
	return out
}

// skillExpScore turns recorded experience into 0..100.
//
//	up to 40  how often it was injected (2 points each, capped)
//	up to 50  how the recorded outcomes went (share of good rows)
//	up to 10  recency (10 inside a week, 5 inside a month)
//
// No data at all scores 0 and costs nothing else: a new skill keeps its match score
// and only loses a tiebreak.
func skillExpScore(e skillExp, now time.Time) int {
	score := e.Injections * 2
	if score > 40 {
		score = 40
	}
	if total := e.Good + e.Weak; total > 0 {
		score += int(float64(e.Good)/float64(total)*50 + 0.5)
	}
	if e.LastInjected != "" {
		if t, err := time.Parse(time.RFC3339, e.LastInjected); err == nil {
			switch d := now.Sub(t); {
			case d <= 7*24*time.Hour && d >= -24*time.Hour:
				score += 10
			case d <= 30*24*time.Hour && d >= -24*time.Hour:
				score += 5
			}
		}
	}
	if score > 100 {
		score = 100
	}
	if score < 0 {
		score = 0
	}
	return score
}

// skillExpReason says, in one readable line, what the score is based on.
func skillExpReason(e skillExp) string {
	var parts []string
	if e.Injections > 0 {
		parts = append(parts, "عدد مرات الحقن: "+strconv.Itoa(e.Injections))
	}
	if total := e.Good + e.Weak; total > 0 {
		parts = append(parts, "النتايج: "+strconv.Itoa(e.Good)+" نجاح من "+strconv.Itoa(total))
	}
	if len(parts) == 0 {
		return "مفيش تجربة مسجلة، الترتيب على المطابقة بس"
	}
	return strings.Join(parts, "، ")
}

// skillCandidate is one skill competing for a slot in the injection.
type skillCandidate struct {
	Name  string `json:"name"`
	Match int    `json:"match"`
	Exp   int    `json:"exp"`
	Final int    `json:"final"`
	Why   string `json:"why"`
}

// rankSkillCandidates orders injection candidates. Match decides first, experience
// orders the ones that match equally well, and the name keeps the order stable when
// everything else ties. Pure.
func rankSkillCandidates(cs []skillCandidate, exp map[string]skillExp, now time.Time) []skillCandidate {
	out := append([]skillCandidate(nil), cs...)
	for i := range out {
		e := exp[skillExpKey(out[i].Name)]
		out[i].Exp = skillExpScore(e, now)
		out[i].Final = out[i].Match*skillMatchWeight + out[i].Exp
		out[i].Why = skillExpReason(e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Final != out[j].Final {
			return out[i].Final > out[j].Final
		}
		if out[i].Match != out[j].Match {
			return out[i].Match > out[j].Match
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// skillSuggestion is one "فعّل المهارة دي" row with the reason it was suggested.
type skillSuggestion struct {
	Name         string   `json:"name"`
	Collection   string   `json:"collection"`
	Score        int      `json:"score"`
	Injections   int      `json:"injections"`
	MatchedWords []string `json:"matched_words,omitempty"`
	Reasons      []string `json:"reasons"`
}

// skillTokenize splits a task text into lowercase words of 3+ letters or digits.
// Arabic letters and their marks stay together, so a word with harakat is one word.
func skillTokenize(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			w := strings.ToLower(b.String())
			if len([]rune(w)) >= 3 {
				out = append(out, w)
			}
			b.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

// skillWordCounts counts how often each word shows up across the task texts.
func skillWordCounts(texts []string) map[string]int {
	out := map[string]int{}
	for _, t := range texts {
		for _, w := range skillTokenize(t) {
			out[w]++
		}
	}
	return out
}

// skillSuggestions ranks the skills that are still off by how well their own words
// match the words of real tasks, plus prior injections. Pure.
//
// It returns the ordered suggestions and how many task texts were considered, so
// the caller can say "على أساس N مهمة" instead of pretending it knows more.
func skillSuggestions(items []libSkill, injected []skillsInjected, outcomes []skillEntry, taskTexts []string, now time.Time, limit int) ([]skillSuggestion, int) {
	if limit <= 0 {
		limit = skillSuggestionDefault
	}
	if limit > skillSuggestionMax {
		limit = skillSuggestionMax
	}
	words := skillWordCounts(taskTexts)
	exp := skillExpFrom(injected, outcomes)
	out := []skillSuggestion{}
	for _, s := range items {
		if s.Enabled {
			continue // already on: nothing to suggest
		}
		score := 0
		var matched, reasons []string
		seen := map[string]bool{}
		for _, kw := range append([]string{s.Name}, s.Keywords...) {
			k := skillExpKey(kw)
			if len([]rune(k)) < 3 || seen[k] {
				continue
			}
			seen[k] = true
			n, hit := words[k], k
			if n == 0 {
				// English keyword against an Arabic task: the same synonym table the
				// injection uses, so a library written in English still gets suggested.
				for base, syns := range arabicSynonyms {
					if !strings.Contains(k, base) {
						continue
					}
					for _, syn := range syns {
						if c := words[syn]; c > n || (c == n && n > 0 && syn < hit) {
							n, hit = c, syn
						}
					}
				}
			}
			if n == 0 {
				continue
			}
			matched = append(matched, hit)
			add := 3 + n
			if add > 12 {
				add = 12
			}
			score += add
			reasons = append(reasons, "كلمة «"+hit+"» موجودة في "+strconv.Itoa(n)+" من مهامك")
		}
		e := exp[skillExpKey(s.Name)]
		if e.Injections > 0 {
			score += e.Injections * 2
			reasons = append(reasons, "عدد مرات الحقن السابقة: "+strconv.Itoa(e.Injections))
		}
		if score == 0 {
			continue
		}
		if score > 100 {
			score = 100
		}
		out = append(out, skillSuggestion{
			Name: s.Name, Collection: s.Collection, Score: score,
			Injections: e.Injections, MatchedWords: matched, Reasons: reasons,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Injections != out[j].Injections {
			return out[i].Injections > out[j].Injections
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, len(taskTexts)
}

// skillsTaskTexts reads the owner's real task texts: the messages he wrote in the
// project chats, newest first. Nothing else stores prompt text on purpose (the
// routing log keeps task type and model only).
func (g *Gateway) skillsTaskTexts(limit int) []string {
	if g.Mem == nil || limit <= 0 {
		return nil
	}
	rows, err := g.Mem.DB.Query(`SELECT text FROM chat_msgs WHERE who <> 'company' ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil && strings.TrimSpace(t) != "" {
			out = append(out, t)
		}
	}
	return out
}

// handleSkillSuggestions: which switched-off skills are worth turning on.
func (g *Gateway) handleSkillSuggestions(w http.ResponseWriter, r *http.Request) {
	limit := skillSuggestionDefault
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 {
		limit = v
	}
	texts := g.skillsTaskTexts(skillTaskTextsMax)
	if task := strings.TrimSpace(r.URL.Query().Get("task")); task != "" {
		texts = append(texts, task)
	}
	sugg, n := skillSuggestions(g.skillsLoadIndex(), g.skillsRecent(skillInjectionLogMax), g.skillsLoad(), texts, g.now(), limit)
	if sugg == nil {
		sugg = []skillSuggestion{}
	}
	resp := map[string]any{"items": sugg, "count": len(sugg), "task_texts": n}
	if len(sugg) == 0 {
		resp["hint"] = "مفيش اقتراحات دلوقتي، مفيش مهارة متوقفة كلماتها بتتكرر في مهامك. جرّب ?task= بجملة من مهمة جديدة."
	}
	jsonOut(w, resp)
}

// handleSkillRank shows the order the injection would use for one task, so the
// experience weighting is visible instead of buried inside the prompt build.
func (g *Gateway) handleSkillRank(w http.ResponseWriter, r *http.Request) {
	task := strings.TrimSpace(r.URL.Query().Get("task"))
	items := g.skillsLoadIndex()
	enabled := 0
	var cs []skillCandidate
	for _, s := range items {
		if !s.Enabled {
			continue
		}
		enabled++
		if task == "" {
			continue
		}
		if sc := skillScore(task, s); sc > 0 {
			cs = append(cs, skillCandidate{Name: s.Name, Match: sc})
		}
	}
	resp := map[string]any{"task": task, "enabled": enabled, "items": []skillCandidate{}, "count": 0}
	if task == "" {
		resp["hint"] = "اكتب المهمة في ?task= عشان تشوف ترتيب المرشحين للحقن."
		jsonOut(w, resp)
		return
	}
	ranked := rankSkillCandidates(cs, skillExpFrom(g.skillsRecent(skillInjectionLogMax), g.skillsLoad()), g.now())
	if ranked == nil {
		ranked = []skillCandidate{}
	}
	resp["items"], resp["count"] = ranked, len(ranked)
	if len(ranked) == 0 {
		resp["hint"] = "مفيش مهارة مفعّلة بتطابق المهمة دي، فمفيش حاجة هتتحقن."
	}
	jsonOut(w, resp)
}

// registerSkillsRank wires this stream's suggestion endpoints.
func (g *Gateway) registerSkillsRank(mux *http.ServeMux) {
	g.regAPI(mux, "/api/skills/suggestions", g.handleSkillSuggestions)
	g.regAPI(mux, "/api/skills/rank", g.handleSkillRank)
}
