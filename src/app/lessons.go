package app

// 5, the part Mo asked for on 5 December: the rule base for errors and lessons. Every failure
// is recorded, fixed, and closed with a lesson and a regression test; model defects are named
// by rule instead of guesswork; and the rules of lessons that are still open are read before
// each step so the same mistake is not made twice.
//
// It builds on the lessons table that already exists (memory.go) instead of adding a second
// store: the table keeps the failure and the rule, and lessons_closure keeps the test that
// proves a lesson is closed.

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

var lessonTestRe = regexp.MustCompile(`^Test[A-Za-z0-9_]+$`)

func (g *Gateway) lessonSchema() {
	g.Mem.DB.Exec(`CREATE TABLE IF NOT EXISTS lessons_closure(
		lesson_id INTEGER PRIMARY KEY, test TEXT NOT NULL, ts TEXT NOT NULL)`)
}

// addLessonRow records a failure and the rule that comes out of it.
func (g *Gateway) addLessonRow(what, rule string) (int64, error) {
	what, rule = strings.TrimSpace(what), strings.TrimSpace(rule)
	if what == "" || rule == "" {
		return 0, errors.New("الدرس لازم يقول إيه اللي فشل وإيه القاعدة")
	}
	g.lessonSchema()
	res, err := g.Mem.DB.Exec(`INSERT INTO lessons(ts,category,cause,rule) VALUES(?,?,?,?)`,
		time.Now().Format(time.RFC3339), "خطأ", what, rule)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// closeLessonRow closes a lesson only with a regression test. Without one it stays open,
// because "اتصلح" without a test that proves it is the claim Mo does not accept.
func (g *Gateway) closeLessonRow(id int64, test string) error {
	test = strings.TrimSpace(test)
	if !lessonTestRe.MatchString(test) {
		return errors.New("مش هيتقفل من غير تست رجوع: اكتب اسم تست Go زي TestSomething")
	}
	g.lessonSchema()
	var n int
	if err := g.Mem.DB.QueryRow(`SELECT count(*) FROM lessons WHERE id=?`, id).Scan(&n); err != nil || n == 0 {
		return errors.New("الدرس مش موجود")
	}
	_, err := g.Mem.DB.Exec(`INSERT OR REPLACE INTO lessons_closure(lesson_id,test,ts) VALUES(?,?,?)`,
		id, test, time.Now().Format(time.RFC3339))
	return err
}

// openLessonRules is every rule whose lesson is not closed yet.
func (g *Gateway) openLessonRules() []string {
	g.lessonSchema()
	rows, err := g.Mem.DB.Query(`SELECT COALESCE(rule,'') FROM lessons
		WHERE COALESCE(rule,'')<>'' AND id NOT IN (SELECT lesson_id FROM lessons_closure) ORDER BY id DESC LIMIT 12`)
	if err != nil || rows == nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if rows.Scan(&r) == nil && strings.TrimSpace(r) != "" {
			out = append(out, strings.TrimSpace(r))
		}
	}
	return out
}

// lessonsBeforeStep is what the engine reads before each step: the rules of the lessons that
// are still open, and nothing else. A closed lesson is already proved by its test.
func (g *Gateway) lessonsBeforeStep() string {
	rules := g.openLessonRules()
	if len(rules) == 0 {
		return ""
	}
	return "دروس من أخطاء حصلت قبل كده، طبّقها من غير ما حد يفكّرك:\n- " + strings.Join(rules, "\n- ")
}

// modelDefectRule names a model defect by rule, so a failure is recognised instead of guessed.
// It reads the error text the provider gave, nothing else.
func modelDefectRule(s string) string {
	t := strings.ToLower(s)
	switch {
	case strings.Contains(t, "context length") || strings.Contains(t, "maximum context") || strings.Contains(t, "too many tokens"):
		return "الكلام أطول من نافذة الموديل: قصّر السياق أو لخّصه قبل الإرسال"
	case strings.Contains(t, "rate limit") || strings.Contains(t, "429") || strings.Contains(t, "quota"):
		return "حد الطلبات: استنى شوية أو بدّل الحساب، متعيدش بنفس الحساب فورًا"
	case strings.Contains(t, "invalid json") || strings.Contains(t, "unexpected token") || strings.Contains(t, "failed to parse"):
		return "الرد مش JSON صالح: اطلب صيغة صريحة وأعد المحاولة مرة واحدة بس"
	case (strings.Contains(t, "finish_reason") && strings.Contains(t, "length")) || strings.Contains(t, "truncated"):
		return "الرد اتقطع: زوّد حد التوكنز أو قسّم الطلب"
	case strings.Contains(t, "timeout") || strings.Contains(t, "deadline exceeded"):
		return "مهلة: قصّر الطلب أو زوّد المهلة، وسجّل إن الموديل بطيء"
	case strings.Contains(t, "refus") || strings.Contains(t, "cannot assist") || strings.Contains(t, "can't help"):
		return "رفض: أعد صياغة الطلب من غير الجزء اللي اترفض"
	case strings.Contains(t, "unauthorized") || strings.Contains(t, "401") || strings.Contains(t, "invalid api key"):
		return "المفتاح مرفوض: الحساب ده ميت، بدّله أو اقفله"
	case strings.TrimSpace(s) == "":
		return "رد فاضي من الموديل: اعتبره فشل ومتعيدهوش بنفس الطلب"
	}
	return ""
}
