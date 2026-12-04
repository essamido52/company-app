package app

// Plan generation: the plan is sized to the project and to what is left of today's requests,
// and a reply is only accepted when it is really a plan. A model answering with chat text
// ("send me the spec") must never be imported as plan items, and a one-page project must not
// become 40 items that eat a free key's daily limit.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	planMinItems    = 1  // a plan with no item is not a plan
	planReqPerItem  = 3  // one build, one review, one retry on average
	planOverhead    = 4  // the plan call itself, its retry, the spec check
	planAbsoluteCap = 80 // no project plan is bigger than this, whatever the spec says
)

var planWaitingRe = regexp.MustCompile(`(?i)(مستني|مستنيك|ابعت(لي|ـلي)?\s+(ال)?مواصفات|send me the spec|waiting for (the )?spec|please provide)`)

// planSizeCap is the most items a plan for this spec may have: it follows the size of the
// spec, not the model's appetite.
func planSizeCap(spec string) int {
	n := len([]rune(spec))
	feat := 0
	for _, l := range strings.Split(spec, "\n") {
		if bulletRe.MatchString(l) {
			feat++
		}
	}
	var c int
	switch {
	case n <= 2500:
		c = 12
	case n <= 6000:
		c = 25
	case n <= 15000:
		c = 45
	default:
		c = planAbsoluteCap
	}
	if feat > 0 { // a spec that lists few features does not need a long plan
		if f := feat*2 + 4; f < c {
			c = f
		}
	}
	if c < 6 {
		c = 6
	}
	return c
}

// planHeadroom is how many requests are left today across the providers the owner gave a daily
// limit, and the project's own daily request budget. known is false when neither exists: the
// app has no verified limit of its own, so it never invents one.
func (g *Gateway) planHeadroom(project string) (left int, known bool) {
	best := -1
	g.refreshTiers(tierFreshFor) // a metadata read, not a model request; a failure just means no suggestion
	limits, sug := g.effectiveLimits()
	if len(limits) > 0 {
		sum := 0
		for _, b := range sdBars(g.sdLogRows(1), limits) {
			if b.Limit > 0 {
				r := b.Limit - b.Used
				if s, ok := sug[b.Provider]; ok && s.Applied && s.Remaining < r { // the provider's own count is lower: it saw requests we did not
					r = s.Remaining
				}
				if r > 0 {
					sum += r
				}
			}
		}
		best = sum
	}
	if r := g.quotaRuleFor(g.quotaProject(project)); r != nil && r.MaxRequests > 0 && r.Period != "total" {
		if q := r.MaxRequests - r.UsedReq; best < 0 || q < best {
			if q < 0 {
				q = 0
			}
			best = q
		}
	}
	return best, best >= 0
}

// planCap is the final item cap: the size cap, lowered when today's requests would not cover it.
func (g *Gateway) planCap(project, spec string) (cap, headroom int, known bool) {
	cap = planSizeCap(spec)
	headroom, known = g.planHeadroom(project)
	if known {
		if f := (headroom - planOverhead) / planReqPerItem; f < cap {
			cap = f
		}
	}
	return
}

// planShape says whether a reply is a plan, and how many items and phases it has.
func planShape(txt string) (items, heads int, why string) {
	for _, l := range strings.Split(txt, "\n") {
		if headRe.MatchString(l) {
			heads++
		} else if bulletRe.MatchString(l) {
			items++
		}
	}
	switch {
	case strings.TrimSpace(txt) == "":
		return 0, 0, "الرد فاضي"
	case heads == 0:
		return items, heads, "الرد مفيهوش عناوين مراحل (# المرحلة ...): ده شكل شات مش خطة"
	case items < planMinItems:
		return items, heads, "الرد مفيهوش نقاط مرقمة"
	case planWaitingRe.MatchString(txt) && items < 4:
		return items, heads, "الرد بيطلب مواصفات أو بيستنى حاجة: ده شات مش خطة"
	}
	return items, heads, ""
}

// generatePlan asks for a plan, checks it, and asks once more when it is the wrong shape or too
// long. It never imports anything itself.
func (g *Gateway) generatePlan(ctx context.Context, e *Engine, project, spec string, cap int) (txt string, items int, tries int, why string, err error) {
	user := string(spec)
	sys := planSystem + "\nالحد الأقصى لعدد النقاط: " + strconv.Itoa(cap) + " نقطة (اجمع الشغل الصغير في نقطة واحدة). لازم رد فيه عناوين مراحل ونقاط مرقمة بس، من غير أي كلام تاني."
	for tries = 1; tries <= 2; tries++ {
		txt, _, err = e.llm(ctx, "auto", project, []Msg{{"system", sys}, {"user", user}})
		if err != nil {
			return "", 0, tries, "", err
		}
		var heads int
		items, heads, why = planShape(txt)
		_ = heads
		if why == "" && items > cap {
			why = "الخطة طلعت " + strconv.Itoa(items) + " نقطة والحد لمشروع بالحجم ده " + strconv.Itoa(cap)
		}
		if why == "" {
			return txt, items, tries, "", nil
		}
		user = string(spec) + "\n\n(الرد اللي فات اتقفل: " + why + ". رجّع خطة بالشكل المطلوب بس، مش أكتر من " + strconv.Itoa(cap) + " نقطة.)"
	}
	return txt, items, 2, why, nil
}

func (g *Gateway) planRejectedPath(dir string) string { return filepath.Join(dir, "PLAN.rejected.md") }

func planWriteRejected(g *Gateway, dir, txt string) {
	os.WriteFile(g.planRejectedPath(dir), []byte(txt), 0o644)
}
