package app

// Stream: the company ladder, built the way the design decisions file describes
// it rather than as an escalation by attempt count. The agreed structure is:
// maestro/manager at the top, then a general supervisor, then one supervisor per
// team, then the builder and reviewer teams, and small cheap courier models doing
// the light work. An error is fixed at the lowest level that can fix it, and only
// escalates when that level has failed. Models are chosen by measured strength
// (the bench), never by a hardcoded name list, and the general rules plus the
// project's own rules ride along on every step.

import (
	"sort"
	"strings"
)

// ladderLevel is where a step sits in the company. The numbers are ordered from
// the bottom of the ladder to the top so escalation is a comparison.
const (
	lvlCourier = iota // small cheap model, light errands
	lvlBuilder
	lvlReviewer
	lvlTeamSupervisor
	lvlGeneralSupervisor
	lvlMaestro
)

// ladderRole is one rung: who it is, what it does, and the strongest tier it may
// use (1 is strongest, 9 is a light task, same scale as the tier table).
type ladderRole struct {
	Level  int    `json:"level"`
	Key    string `json:"key"`
	Arabic string `json:"arabic"`
	Duty   string `json:"duty"`
	Tier   int    `json:"tier"`
}

// companyLadder is the whole company, bottom to top.
type companyLadder struct {
	Roles []ladderRole `json:"roles"`
}

// defaultLadder returns the agreed structure. Nothing here is a model name: the
// tier says how strong the model has to be, and the bench decides which model
// that is at run time.
func defaultLadder() companyLadder {
	return companyLadder{Roles: []ladderRole{
		{Level: lvlCourier, Key: "courier", Arabic: "الحاوي", Tier: 9,
			Duty: "مهام خفيفة: نقل نص، تلخيص، ملء خانة. أرخص موديل يقدر عليها."},
		{Level: lvlBuilder, Key: "builder", Arabic: "فريق البناء", Tier: 6,
			Duty: "يكتب الكود ويصلّح أخطاء البناء والاختبارات."},
		{Level: lvlReviewer, Key: "reviewer", Arabic: "فريق المراجعة", Tier: 4,
			Duty: "يراجع كود البناء ويصلّح أخطاء المنطق اللي الباني ما عرفهاش."},
		{Level: lvlTeamSupervisor, Key: "team-supervisor", Arabic: "مشرف الفريق", Tier: 3,
			Duty: "يحل أخطاء التصميم والمواصفات اللي فريق واحد مش قادر يحلها."},
		{Level: lvlGeneralSupervisor, Key: "general-supervisor", Arabic: "المشرف العام", Tier: 2,
			Duty: "يتدخل لما الخطأ يتكرر عبر الفرق أو يتعارض مع قرار سابق."},
		{Level: lvlMaestro, Key: "maestro", Arabic: "المدير", Tier: 1,
			Duty: "القرار الأخير: المعمار، التعارضات، وتغيير الخطة."},
	}}
}

// ladderRoleAt returns the rung at a level, falling back to the builder so a bad
// number can never leave a step without a role.
func (l companyLadder) ladderRoleAt(level int) ladderRole {
	for _, r := range l.Roles {
		if r.Level == level {
			return r
		}
	}
	for _, r := range l.Roles {
		if r.Level == lvlBuilder {
			return r
		}
	}
	return ladderRole{Level: lvlBuilder, Key: "builder", Arabic: "فريق البناء", Tier: 6}
}

// ladderErrorKind classifies a failure so it goes to the lowest level that can
// actually fix it, instead of climbing on attempt count alone.
type ladderErrorKind string

const (
	errBuild    ladderErrorKind = "build"    // the code does not compile or does not format
	errTest     ladderErrorKind = "test"     // it compiles and a test fails
	errLogic    ladderErrorKind = "logic"    // the reviewer says the behaviour is wrong
	errDesign   ladderErrorKind = "design"   // the spec or the design is the problem
	errRepeat   ladderErrorKind = "repeat"   // the same failure keeps coming back
	errConflict ladderErrorKind = "conflict" // it contradicts an earlier decision
)

// ladderKindOf reads the gate results and the repeat count and says what kind of
// problem this is.
func ladderKindOf(failures []string, repeats int) ladderErrorKind {
	if repeats >= 2 {
		return errRepeat
	}
	for _, f := range failures {
		low := strings.ToLower(f)
		switch {
		case strings.Contains(low, "gofmt"), strings.Contains(low, "build"), strings.Contains(low, "compile"),
			strings.Contains(low, "syntax"), strings.Contains(low, "يبني"), strings.Contains(low, "كومبايل"):
			return errBuild
		case strings.Contains(low, "test"), strings.Contains(low, "اختبار"):
			return errTest
		case strings.Contains(low, "lint"), strings.Contains(low, "مراجعة"), strings.Contains(low, "review"):
			return errLogic
		case strings.Contains(low, "spec"), strings.Contains(low, "مواصفات"), strings.Contains(low, "design"), strings.Contains(low, "تصميم"):
			return errDesign
		case strings.Contains(low, "conflict"), strings.Contains(low, "تعارض"), strings.Contains(low, "قرار"):
			return errConflict
		}
	}
	return errBuild
}

// ladderStartLevel is the lowest level that can fix this kind of problem, which is
// where the fix starts: the company does not send a build error to the manager.
func ladderStartLevel(kind ladderErrorKind) int {
	switch kind {
	case errBuild:
		return lvlBuilder
	case errTest, errLogic:
		return lvlReviewer
	case errDesign:
		return lvlTeamSupervisor
	case errRepeat:
		return lvlGeneralSupervisor
	case errConflict:
		return lvlMaestro
	}
	return lvlBuilder
}

// ladderNextLevel returns where the next attempt runs. The error kind decides who
// can fix it: if the level that can fix this kind sits above the current one, the
// work moves straight there (a spec problem is not a build problem), and if it sits
// at or below, the rung climbs one at a time. A success stays where it is.
func ladderNextLevel(level int, kind ladderErrorKind, fixed bool) int {
	if fixed {
		return level
	}
	if need := ladderStartLevel(kind); need > level {
		return need
	}
	if level < lvlMaestro {
		return level + 1
	}
	return lvlMaestro
}

// ladderBand is the slice of the measured strength order a rung may use, as
// 1-based positions: the maestro gets the single strongest measured model, the
// general supervisor the next one, the team supervisor the one after, and so on
// down to the courier, who takes whatever is left. Six rungs, six different
// model choices, all read from the benchmark rather than from a name list.
func ladderBand(level int) (int, int) {
	switch level {
	case lvlMaestro:
		return 1, 1
	case lvlGeneralSupervisor:
		return 2, 2
	case lvlTeamSupervisor:
		return 3, 3
	case lvlReviewer:
		return 4, 6
	case lvlBuilder:
		return 7, 12
	default: // courier: everything that is left
		return 13, 1 << 20
	}
}

// ladderPick chooses the model for a rung out of the models measured by the bench.
// ranked is strongest first. A rung's tier is the weakest strength it accepts, so
// the pick is the cheapest model that still meets it: a courier gets a light model,
// a builder gets a medium one, and the maestro gets the strongest. Nothing is
// downgraded silently: if no measured model meets the rung, the answer is no.
func ladderPick(role ladderRole, ranked []string, tiers map[string]int) (string, bool) {
	type cand struct {
		model string
		tier  int
	}
	var cs []cand
	for _, m := range ranked {
		t := tiers[m]
		if t == 0 {
			t = 9 // an unmeasured model is only trusted with light work
		}
		if t <= role.Tier {
			cs = append(cs, cand{model: m, tier: t})
		}
	}
	if len(cs) == 0 {
		return "", false
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].tier > cs[j].tier })
	return cs[0].model, true
}

// ladderPlan is what the engine asks for before an attempt: which rung, which
// model, and the rules that ride along.
func (l companyLadder) ladderPlan(level int, kind ladderErrorKind, ranked []string, tiers map[string]int) (ladderRole, string, bool) {
	role := l.ladderRoleAt(level)
	model, ok := ladderPick(role, ranked, tiers)
	return role, model, ok
}

// ladderRules assembles the rules that apply on every step: the general rules and
// the project's own rules, with nothing invented when either is missing.
func ladderRules(general, project string) string {
	var parts []string
	if s := strings.TrimSpace(general); s != "" {
		parts = append(parts, "قواعد عامة:\n"+s)
	}
	if s := strings.TrimSpace(project); s != "" {
		parts = append(parts, "قواعد المشروع:\n"+s)
	}
	return strings.Join(parts, "\n\n")
}

// ladderBandFor returns the band of one level as a pair, so a caller can ask the
// router about it without building a hint string twice.
func ladderBandFor(level int) ([2]int, bool) {
	lo, hi := ladderBand(level)
	if lo <= 0 || hi < lo {
		return [2]int{}, false
	}
	return [2]int{lo, hi}, true
}

// ladderStep is what the engine asks for before an attempt: the role name to show
// and the model hint the router understands. The router knows three strengths
// (light, build, strong), so the rungs map onto those; a courier with no light
// model available moves up to the builder instead of failing the step.
// 208: ladderHintAt: نفس اختيار ladderStep من غير أي أثر جانبي.
func (e *Engine) ladderHintAt(level int) string {
	_, hint := e.ladderStep(level)
	return hint
}

// 208: ladderSameModel بيقول إن الصعود لدور أعلى بيوصل لنفس الموديل فعليًا.
// المقارنة بأول مرشح في كل نطاق، ولو مفيش مرشح في الاتنين بيرجّع false.
func (g *Gateway) ladderSameModel(h1, h2 string) bool {
	a, b := g.bandCandidates(h1), g.bandCandidates(h2)
	if len(a) == 0 || len(b) == 0 {
		return h1 == h2
	}
	return a[0].Acc.Provider == b[0].Acc.Provider && a[0].Model == b[0].Model
}

func (e *Engine) ladderStep(level int) (string, string) {
	role := defaultLadder().ladderRoleAt(level)
	lo, hi := ladderBand(level)
	hint := "auto-band:" + itoa(lo) + ":" + itoa(hi)
	if len(e.g.bandCandidates(hint)) > 0 {
		return role.Arabic, hint
	}
	// This rung has no model right now. Widening to "auto" would hand the step to
	// whatever the router likes and quietly switch the ladder off, so the search
	// moves to the nearest rung with a model, and only towards stronger models:
	// a rung never borrows a weaker one. Higher level numbers are the stronger
	// rungs (the courier is 0, the maestro is the top). When nothing is found the
	// exact band is returned anyway, so the stop message names what is missing.
	for lv := level + 1; lv <= lvlMaestro; lv++ {
		if band, ok := ladderBandFor(lv); ok && len(e.g.bandCandidates("auto-band:"+itoa(band[0])+":"+itoa(band[1]))) > 0 {
			return role.Arabic, "auto-band:" + itoa(band[0]) + ":" + itoa(band[1])
		}
	}
	return role.Arabic, hint
}
