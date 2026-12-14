package app

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// z250: الـmux بيتبني مرة واحدة. الفئة دي (تزامن) بتضرب عند المستخدم مش في الـCI:
// Handler() كانت بتبني mux جديد وتعيد تسجيل كل الراوتس في كل نداء، والتسجيل بيكتب
// على g.apiRoutes — فطلبين متوازيين = كتابة متزامنة على نفس الـslice = crash.

// (١) النداء المتكرر مابيسجّلش راوتس ومابيرجّعش handler جديد.
func TestZ250HandlerDoesNotRegisterRoutesPerCall(t *testing.T) {
	g := testGW(t)
	before := len(g.apiRoutes)
	if before == 0 {
		t.Fatal("مفيش راوتس متسجلة في الجيت واي")
	}
	first := fmt.Sprintf("%p", g.Handler())
	for i := 0; i < 5; i++ {
		if got := fmt.Sprintf("%p", g.Handler()); got != first {
			t.Fatalf("Handler() رجّعت handler جديد في النداء %d: %s != %s", i+2, got, first)
		}
	}
	if after := len(g.apiRoutes); after != before {
		t.Fatalf("Handler() سجّلت راوتس من جديد: %d قبل، %d بعد", before, after)
	}
}

// (٢) كل راوت متسجل مرة واحدة، ومفيش تكرار.
func TestZ250EveryRouteIsRegisteredExactlyOnce(t *testing.T) {
	g := testGW(t)
	seen := map[string]int{}
	for _, p := range g.apiRoutes {
		seen[p]++
	}
	var dup []string
	for p, n := range seen {
		if n > 1 {
			dup = append(dup, fmt.Sprintf("%s ×%d", p, n))
		}
	}
	if len(dup) > 0 {
		t.Fatalf("راوتس متسجلة أكتر من مرة: %s", strings.Join(dup, "، "))
	}
	if len(seen) < 250 {
		t.Fatalf("عدد الراوتس أقل من المتوقع: %d", len(seen))
	}
}

// (٣) طلبات متوازية على نفس الـhandler. ده اللي بيتشغّل تحت -race في البوابة تحت.
func TestZ250ConcurrentRequestsProbe(t *testing.T) {
	// بيشتغل عادي في الشغل العادي، وبيتشغّل تاني تحت -race من البوابة اللي تحت.
	g := testGW(t)
	h := g.Handler()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 6; j++ {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, localReq("GET", "http://127.0.0.1/api/status", nil))
				if rec.Code == 0 {
					t.Error("رد فاضي على /api/status")
					return
				}
			}
		}()
	}
	wg.Wait()
}

// (٤) بوابة -race دائمة: بتشغّل الفحص تحت race detector على لينكس، وأي race
// بيفشّل الرن. مش «ماظهرش عندي»: لازم يظهر بالـ-race.
func TestZ250RaceDetectorGate(t *testing.T) {
	if os.Getenv("Z250_RACE_CHILD") == "1" {
		return // الابن جوه الفحص نفسه
	}
	goBin, ok := toolPath("go")
	if !ok {
		t.Fatal("go مش موجود: بوابة -race ماقدرتش تشتغل، وده مش إعفاء")
	}
	if runtime.GOOS != "linux" {
		t.Logf("race detector على %s: النتيجة بتتقرأ، والأدق على لينكس", runtime.GOOS)
	}
	cmd := exec.Command(goBin, "test", "-race", "-count=1", "-run", "TestZ250ConcurrentRequestsProbe", "./")
	cmd.Env = append(os.Environ(), "Z250_RACE_CHILD=1")
	out, err := cmd.CombinedOutput()
	text := string(out)
	if strings.Contains(text, "DATA RACE") {
		t.Fatalf("race detector لقى race في مسار الطلبات:\n%s", tailOf(text, 40))
	}
	if err != nil {
		t.Fatalf("بوابة -race فشلت (%v):\n%s", err, tailOf(text, 40))
	}
	t.Logf("REAL RACE GATE: %s", firstLine(text))
}

func tailOf(s string, n int) string {
	ls := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}
