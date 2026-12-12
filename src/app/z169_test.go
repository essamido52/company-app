package app

import (
	"testing"
	"time"
)

// 169: the program crashed with a nil pointer in Engine.emit. The memory store existed but
// its database did not, every caller checked only the Memory for nil, and the auto-build
// goroutine took the whole program down. A store without a database must answer "nothing".
func TestZ169EmitAndAutoBuildSurviveAMemoryWithoutADatabase(t *testing.T) {
	g := testGW(t)
	g.Mem = &Memory{Root: t.TempDir()} // the memory exists, the database does not
	e := g.engine()

	e.emit("p169", "info", "البناء التلقائي", "", 0, "سطر") // this line used to panic

	if evs, err := e.Events("p169", 0, 10); err != nil || len(evs) != 0 {
		t.Fatalf("events without a database must be empty, not an error: %v %v", evs, err)
	}
	if got := e.finalReport("p169"); got == "" {
		t.Fatalf("the final report must still be a sentence")
	}
	if got := g.chatHistory("p169", 5); len(got) != 0 {
		t.Fatalf("chat history without a database must be empty: %v", got)
	}
	g.addChat("p169", "user", "سلام") // must not panic either

	// the goroutine that crashed in the field
	if err := g.setAutoBuild(true); err != nil {
		t.Fatalf("turning the toggle on: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.autoBuildStep("p169")
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("autoBuildStep did not return")
	}
	time.Sleep(400 * time.Millisecond) // let the goroutine it starts finish; a panic there would take the test binary down
}
