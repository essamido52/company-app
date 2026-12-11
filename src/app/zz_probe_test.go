package app

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProbeWaitFrameThroughFullHandler(t *testing.T) {
	g, _, hits := pollSetup(t, okPoll)
	oldGap := pollMinGap
	pollMinGap = 2 * time.Second
	t.Cleanup(func() { pollMinGap = oldGap })
	oldSleep := pollSleep
	pollSleep = func(ctx context.Context, d time.Duration) error { time.Sleep(d); return nil }
	t.Cleanup(func() { pollSleep = oldSleep })
	g.P.Root = t.TempDir()
	g.ownerToken = "tok"
	send := func() string {
		rec := httptest.NewRecorder()
		r := localReq("POST", "http://127.0.0.1/api/chat/stream", strings.NewReader(`{"Project":"pp","Text":"سلام"}`))
		r.Header.Set("X-Owner-Token", g.ownerToken)
		g.Handler().ServeHTTP(rec, r)
		return rec.Body.String()
	}
	send()
	out := send()
	fmt.Printf("hits=%d body=%q\n", *hits, out[:min(len(out), 400)])
	if !strings.Contains(out, `"wait"`) {
		t.Fatalf("no wait frame through the full handler")
	}
}
