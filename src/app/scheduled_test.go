package app

import (
	"context"
	"testing"
	"time"
)

func TestStreamCScheduleDue(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC)
	hourly := scScheduleTask{Kind: "command", Every: "hourly", Enabled: true, Command: "go", Project: "p"}
	if !scScheduleDue(hourly, now) {
		t.Fatal("a new hourly task is due")
	}
	hourly.LastRun = now.Add(-30 * time.Minute)
	if scScheduleDue(hourly, now) {
		t.Fatal("hourly task ran 30 minutes ago, not due")
	}
	hourly.LastRun = now.Add(-61 * time.Minute)
	if !scScheduleDue(hourly, now) {
		t.Fatal("hourly task ran 61 minutes ago, due")
	}
	daily := scScheduleTask{Kind: "command", Every: "daily", At: "09:00", Enabled: true, Command: "go", Project: "p"}
	if !scScheduleDue(daily, now) {
		t.Fatal("daily task at 09:00 is due at 10:30")
	}
	daily.LastRun = now.Add(-time.Hour)
	if scScheduleDue(daily, now) {
		t.Fatal("daily task already ran today")
	}
	late := scScheduleTask{Kind: "command", Every: "daily", At: "23:00", Enabled: true}
	if scScheduleDue(late, now) {
		t.Fatal("daily task at 23:00 is not due at 10:30")
	}
	off := scScheduleTask{Kind: "command", Every: "hourly", Enabled: false}
	if scScheduleDue(off, now) {
		t.Fatal("a disabled task is never due")
	}
}

func TestStreamCScheduleTickRunsCommand(t *testing.T) {
	g := testGW(t)
	scProject(t, g, "schedproj", map[string]string{"a.txt": "x"})
	tasks := []scScheduleTask{{
		ID: "t1", Project: "schedproj", Kind: "command", Every: "hourly",
		Command: "go", Args: []string{"version"}, Enabled: true,
	}}
	if err := g.scSaveSchedule(tasks); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ran := g.scScheduleTick(context.Background(), now)
	if len(ran) != 1 {
		t.Fatalf("ran = %v", ran)
	}
	saved := g.scLoadSchedule()
	if len(saved) != 1 || saved[0].LastRun.IsZero() {
		t.Fatalf("last run not recorded: %+v", saved)
	}
	if saved[0].LastState == "" {
		t.Fatal("last state not recorded")
	}
	if again := g.scScheduleTick(context.Background(), now.Add(time.Minute)); len(again) != 0 {
		t.Fatalf("task ran twice in the same hour: %v", again)
	}
}

func TestStreamCScheduleRejectsBadCommand(t *testing.T) {
	g := testGW(t)
	code, out := scPost(t, g, "/api/schedule", map[string]any{"tasks": []map[string]any{{
		"project": "p", "kind": "command", "every": "hourly", "command": "rm", "enabled": true,
	}}})
	if code != 400 {
		t.Fatalf("dangerous scheduled command should be refused: %d %v", code, out)
	}
}
