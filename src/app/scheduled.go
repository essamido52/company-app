package app

// C13: an internal schedule for project tasks, kept in data/schedule.json. A due
// task either asks the engine to run the project or runs one allowlisted command.
// Nothing else is executed, and a task never runs twice in the same slot.

import (
	"context"
	"net/http"
	"strings"
	"time"
)

type scScheduleTask struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Kind      string    `json:"kind"`  // "engine" or "command"
	Every     string    `json:"every"` // "hourly" or "daily"
	At        string    `json:"at"`    // "HH:MM" for daily
	Command   string    `json:"command"`
	Args      []string  `json:"args"`
	Prompt    string    `json:"prompt"`
	Enabled   bool      `json:"enabled"`
	LastRun   time.Time `json:"last_run"`
	LastState string    `json:"last_state,omitempty"`
}

func scScheduleFile(g *Gateway) string { return scDataFile(g, "schedule.json") }

func (g *Gateway) scLoadSchedule() []scScheduleTask {
	var tasks []scScheduleTask
	_ = readJSON(scScheduleFile(g), &tasks)
	return tasks
}

func (g *Gateway) scSaveSchedule(tasks []scScheduleTask) error {
	return writeJSON(scScheduleFile(g), tasks)
}

// scScheduleDue says whether a task should run now.
func scScheduleDue(t scScheduleTask, now time.Time) bool {
	if !t.Enabled {
		return false
	}
	if t.Kind != "engine" && t.Kind != "command" {
		return false
	}
	if t.Every == "hourly" {
		if t.LastRun.IsZero() {
			return true
		}
		return now.Sub(t.LastRun) >= time.Hour
	}
	if t.Every != "daily" {
		return false
	}
	if t.LastRun.Year() == now.Year() && t.LastRun.YearDay() == now.YearDay() {
		return false
	}
	at := strings.TrimSpace(t.At)
	if at == "" {
		at = "09:00"
	}
	hh, mm, ok := scParseClock(at)
	if !ok {
		return false
	}
	return now.Hour() > hh || (now.Hour() == hh && now.Minute() >= mm)
}

func scParseClock(s string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 || len(parts[0]) == 0 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return 0, 0, false
	}
	h, m := 0, 0
	for _, c := range parts[0] {
		if c < '0' || c > '9' {
			return 0, 0, false
		}
		h = h*10 + int(c-'0')
	}
	for _, c := range parts[1] {
		if c < '0' || c > '9' {
			return 0, 0, false
		}
		m = m*10 + int(c-'0')
	}
	if h > 23 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// scScheduleRunTask performs one task and reports what happened.
func (g *Gateway) scScheduleRunTask(ctx context.Context, t scScheduleTask) string {
	if !scValidProject(t.Project) {
		return "اسم المشروع غير سليم: " + t.Project
	}
	switch t.Kind {
	case "engine":
		e := g.engine()
		if e.Busy() {
			return "المشروع " + t.Project + " شغال دلوقتي، المهمة استنت للدورة اللي بعدها"
		}
		if err := e.Start(t.Project); err != nil {
			return "مقدرتش أبدأ تشغيل " + t.Project + ": " + err.Error()
		}
		return "بدأت دورة شغل على " + t.Project
	case "command":
		dir, err := scProjectDir(g, t.Project)
		if err != nil {
			return err.Error()
		}
		res, err := scRunLogged(ctx, dir, g.P.Logs(), 2*time.Minute, t.Command, t.Args)
		if err != nil {
			return "الأمر اترفض: " + err.Error()
		}
		return res.Message
	}
	return "نوع مهمة مش معروف: " + t.Kind
}

// scScheduleTick runs every due task and records the result.
func (g *Gateway) scScheduleTick(ctx context.Context, now time.Time) []map[string]any {
	tasks := g.scLoadSchedule()
	if len(tasks) == 0 {
		return nil
	}
	var out []map[string]any
	changed := false
	for i := range tasks {
		if !scScheduleDue(tasks[i], now) {
			continue
		}
		msg := g.scScheduleRunTask(ctx, tasks[i])
		tasks[i].LastRun = now
		tasks[i].LastState = msg
		changed = true
		out = append(out, map[string]any{"id": tasks[i].ID, "project": tasks[i].Project, "result": msg})
	}
	if changed {
		_ = g.scSaveSchedule(tasks)
	}
	return out
}

func (g *Gateway) handleSchedule(w http.ResponseWriter, r *http.Request) {
	tasks := g.scLoadSchedule()
	if r.Method == "POST" {
		var in struct {
			Tasks []scScheduleTask `json:"tasks"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		seen := map[string]bool{}
		for i := range in.Tasks {
			t := &in.Tasks[i]
			if strings.TrimSpace(t.ID) == "" {
				t.ID = "task-" + scItoa(len(seen)+1)
			}
			if seen[t.ID] {
				writeErr(w, 400, "فيه أكتر من مهمة بنفس الـ id: "+t.ID)
				return
			}
			seen[t.ID] = true
			if !scValidProject(t.Project) {
				writeErr(w, 400, "اسم مشروع غير سليم: "+t.Project)
				return
			}
			if t.Every != "hourly" && t.Every != "daily" {
				writeErr(w, 400, "التكرار لازم يكون hourly أو daily")
				return
			}
			if t.Kind == "command" {
				if err := scCheckCommand(t.Command, t.Args); err != nil {
					writeErr(w, 400, err.Error())
					return
				}
			} else if t.Kind != "engine" {
				writeErr(w, 400, "نوع المهمة لازم يكون engine أو command")
				return
			}
			if t.Every == "daily" {
				if _, _, ok := scParseClock(t.At); !ok {
					t.At = "09:00"
				}
			}
		}
		if err := g.scSaveSchedule(in.Tasks); err != nil {
			writeErr(w, 400, "مقدرتش أحفظ الجدول")
			return
		}
		tasks = in.Tasks
	}
	out := map[string]any{"count": len(tasks), "tasks": tasks}
	if len(tasks) == 0 {
		out["hint"] = "مفيش مهام مجدولة. ضيف مهمة كل ساعة أو كل يوم وحدد المشروع."
	}
	jsonOut(w, out)
}

func (g *Gateway) handleScheduleTick(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeErr(w, 405, "POST only")
		return
	}
	ran := g.scScheduleTick(r.Context(), g.now())
	out := map[string]any{"ran": len(ran), "results": ran}
	if len(ran) == 0 {
		out["hint"] = "مفيش مهمة مستحقة دلوقتي."
	}
	jsonOut(w, out)
}
