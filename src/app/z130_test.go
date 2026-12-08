package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

// z130: نقطة مستحيلة ماتقفلش التشغيل. تتسجّل فاشلة، والتشغيل يكمّل ويطلع تقرير.
func TestZ130RunFinishesPastAFailedItem(t *testing.T) {
	llm := func(ctx context.Context, model, project string, msgs []Msg) (string, string, error) {
		if strings.Contains(msgs[0].Content, "مراجع مستقل") {
			return "VERDICT: FAIL: مش كفاية", "m2", nil
		}
		return goodCode, "m1", nil
	}
	g, e := engGW(t, llm)
	s5Project(t, g, "pz", 2)
	e.Gates = func(dir string) ([]GateResult, error) {
		return []GateResult{{ID: "build", Name: "بناء", Applicable: true, Passed: true}}, nil
	}
	e.MinPass = 1
	e.MaxTry = 1
	if err := e.Start("pz"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if e.State("pz").Status == "done" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	st := e.State("pz")
	if st.Status != "done" {
		t.Fatalf("التشغيل لسه %q، لازم يخلص لوحده", st.Status)
	}
	ev, _ := e.Events("pz", 0, 400)
	report := false
	for _, x := range ev {
		if strings.Contains(x.Text, "فشلت") && strings.Contains(x.Text, "عدّت") {
			report = true
		}
	}
	if !report {
		t.Fatal("مفيش تقرير في الآخر بيقول كام عدّى وكام فشل")
	}
}
