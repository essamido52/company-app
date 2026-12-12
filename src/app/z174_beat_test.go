package app

import (
	"testing"
	"time"
)

// z174: النقطة الطويلة لازم تسيب سطر في السجل بدل ما الحالة تفضل «شغالة» بصمت.
func TestZ174LongItemWritesAHeartbeat(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "beat", map[string]string{"SPEC.md": "# سبي\n"})
	g.Eng = &Engine{g: g, runs: map[string]*Run{}, Retry: time.Millisecond, MaxTry: 5, ItemBeat: 30 * time.Millisecond}
	e := g.Eng

	stop := make(chan struct{})
	go e.itemHeartbeat("beat", 3, stop)
	time.Sleep(120 * time.Millisecond)
	close(stop)
	time.Sleep(30 * time.Millisecond)

	ev, err := e.Events("beat", 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) == 0 {
		t.Fatal("مفيش ولا نبضة اتكتبت والنقطة لسه شغالة")
	}
	for _, x := range ev {
		if x.Kind == "info" && x.Item == 3 {
			return
		}
	}
	t.Fatalf("النبضة مش مربوطة بالنقطة 3: %+v", ev)
}
