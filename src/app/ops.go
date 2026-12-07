package app

// Unified operations status: one endpoint reports every background operation with the
// same shape (not started / running with progress / done with result and time / failed
// with reason), so the dashboard shows the whole program's state with zero clicks.

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

type opStatus struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"` // idle running done failed stopped
	Progress string `json:"progress,omitempty"`
	Detail   string `json:"detail,omitempty"`
	When     string `json:"when,omitempty"`
}

func (g *Gateway) opsSnapshot() []opStatus {
	var ops []opStatus

	// model probe
	g.probe.mu.Lock()
	p := probeState{Running: g.probe.Running, Total: g.probe.Total, Done: g.probe.Done, OK: g.probe.OK, Limited: g.probe.Limited, Failed: g.probe.Failed, Started: g.probe.Started, Finished: g.probe.Finished}
	g.probe.mu.Unlock()
	op := opStatus{ID: "probe", Title: "فحص الموديلات"}
	switch {
	case p.Running:
		op.State = "running"
		op.Progress = fmt.Sprintf("%d/%d", p.Done, p.Total)
		op.Detail = fmt.Sprintf("شغال %d · واقع %d لحد دلوقتي", p.OK+p.Limited, p.Failed)
		op.When = p.Started
	case p.Started == "" || (p.Total == 0 && !p.Running):
		op.State = "idle"
		op.Detail = "مفيش موديلات متظبطة لسه — ضيف مفتاح API من صفحة «الموديلات والحسابات»"
	default:
		op.State = "done"
		op.Detail = fmt.Sprintf("شغال %d · واقع %d", p.OK+p.Limited, p.Failed)
		op.When = p.Finished
		if op.When == "" {
			op.When = p.Started
		}
	}
	ops = append(ops, op)

	// quality benchmark
	g.benchSt.mu.Lock()
	b := benchState{Running: g.benchSt.Running, Total: g.benchSt.Total, Done: g.benchSt.Done, Started: g.benchSt.Started, Ended: g.benchSt.Ended, Results: g.benchSt.Results}
	g.benchSt.mu.Unlock()
	op = opStatus{ID: "bench", Title: "اختبار جودة الكود"}
	switch {
	case b.Running:
		op.State = "running"
		op.Progress = fmt.Sprintf("%d/%d", b.Done, b.Total)
		op.When = b.Started
	case b.Started == "":
		op.State = "idle"
		op.Detail = "لسه مابدأش"
	default:
		op.State = "done"
		op.Detail = fmt.Sprintf("اتختبر %d موديل", len(b.Results))
		op.When = b.Ended
	}
	ops = append(ops, op)

	// tool absorption (OpenCode import). What is on this machine is read now, from the
	// files themselves, every time this is shown. data/import.json is only a history of
	// the last import, shown with its date, never as the current state.
	g.mu.Lock()
	imp := g.lastImport
	g.mu.Unlock()
	op = opStatus{ID: "import", Title: "استيراد الأدوات (OpenCode)"}
	nOC, goneOC, scanAt := g.inventoryPresent("opencode-config")
	switch {
	case scanAt == "":
		op.State, op.Detail = "idle", "لسه ماحصلش فحص للجهاز، فمش عارف لو OpenCode موجود"
	case nOC == 0:
		op.State = "idle"
		op.Detail = "OpenCode مش موجود على الجهاز (آخر فحص " + scanAt + ")"
		if goneOC > 0 {
			op.Detail = "OpenCode اتشال من الجهاز (آخر فحص " + scanAt + "). الحسابات اللي اتستوردت منه فضلت محفوظة هنا، ومصدرها OpenCode ومش موجود دلوقتي"
		}
		if imp.When != "" {
			op.Detail += ". آخر استيراد: " + imp.When
			op.When = imp.When
		}
	case imp.When == "":
		op.State, op.Detail = "idle", fmt.Sprintf("OpenCode موجود (%d ملف إعدادات، آخر فحص %s). لسه ماحصلش استيراد", nOC, scanAt)
	default:
		op.State = "done"
		op.Detail = fmt.Sprintf("OpenCode موجود (%d ملف إعدادات، آخر فحص %s). آخر استيراد %s: %s", nOC, scanAt, imp.When, strings.Join(imp.Notes, " · "))
		op.When = imp.When
	}
	ops = append(ops, op)

	// linux-inside status: native build, or WSL2 on Windows. Cached detection,
	// honest states only (installed / missing / native), never implied support.
	// The native app runs without WSL, so the row only shows where Linux matters.
	if NativeUI != "1" || runtime.GOOS == "linux" {
		lx := cachedWSL()
		op = opStatus{ID: "linux", Title: "نظام لينكس"}
		switch lx.State {
		case "native-linux", "installed":
			op.State, op.Detail, op.When = "done", lx.Note, lx.Checked
		default: // missing or unknown
			op.State, op.Detail = "idle", lx.Note
		}
		ops = append(ops, op)
	}

	// self update
	g.mu.Lock()
	u, uAt := g.lastUpdate, g.lastCheckAt
	la, laAt := g.lastApply, g.lastApplyAt
	g.mu.Unlock()
	lastApplySuffix := ""
	if la != "" {
		// A failure is only the current state if nothing landed after it. An install that
		// came later makes it history, and showing it as "آخر تثبيت فشل" is a lie the owner
		// read as "the program never updates".
		stale := strings.HasPrefix(la, "فشل التثبيت") && !g.appliedAt.IsZero() && g.appliedAt.After(laAt)
		if stale {
			lastApplySuffix = " | وآخر محاولة فاشلة كانت " + laAt.Format("15:04") + "، وبعدها اتثبت " + g.appliedVersion + " الساعة " + g.appliedAt.Format("15:04")
		} else if strings.HasPrefix(la, "اتثبت "+Version+" ") {
			la = "شغال " + Version + "، اتحدّث الساعة " + laAt.Format("15:04")
			lastApplySuffix = " | آخر تثبيت " + laAt.Format("15:04") + ": " + la
		} else {
			lastApplySuffix = " | آخر تثبيت " + laAt.Format("15:04") + ": " + la
		}
	}
	op = opStatus{ID: "update", Title: "التحديث التلقائي"}
	switch {
	case uAt.IsZero():
		op.State = "idle"
		op.Detail = "لسه مابدأش" + lastApplySuffix
	case u.Error != "":
		op.State = "failed"
		op.Detail = u.Error + " (آخر فحص " + u.CheckedAt + ", كل التفاصيل في logs/update.log)" + lastApplySuffix
		op.When = u.CheckedAt
	case u.Available && newer(u.Latest, Version):
		op.State = "running"
		op.Detail = "بيثبّت النسخة " + u.Latest + " لوحده" + lastApplySuffix
		op.When = u.CheckedAt
	default:
		op.State = "done"
		op.Detail = "أنت على آخر نسخة (" + Version + ")، آخر فحص " + u.CheckedAt + lastApplySuffix
		op.When = u.CheckedAt
	}
	ops = append(ops, op)

	// local gateway discovery
	g.mu.Lock()
	nAcc := len(g.Accounts)
	g.mu.Unlock()
	op = opStatus{ID: "discovery", Title: "اكتشاف البوابات المحلية"}
	if nAcc == 0 {
		op.State = "running"
		op.Detail = "بندور على بوابات محلية كل دقيقة"
	} else {
		op.State = "done"
		op.Detail = fmt.Sprintf("لقينا %d حساب", nAcc)
	}
	ops = append(ops, op)

	// MCP add-on discovery and engine use
	g.mcp.mu.Lock()
	mAt, mServers, mRefreshing := g.mcp.At, len(g.mcp.Servers), g.mcp.Refreshing
	mServers += len(g.scoutRemote()) // same sources as /api/tools, so the card and the count never disagree
	mCalls, mLast, mLastOK, mLastAt, mLastDur := g.mcp.Calls, g.mcp.LastCall, g.mcp.LastOK, g.mcp.LastAt, g.mcp.LastDur
	g.mcp.mu.Unlock()
	useDetail := ""
	if mCalls > 0 {
		verdict := "نجح"
		if !mLastOK {
			verdict = "فشل"
		}
		useDetail = fmt.Sprintf(" | استخدمها المهندسين %d مرة، آخرها %s (%s في %s خلال %s)", mCalls, mLast, verdict, mLastAt.Format("15:04"), mLastDur)
	}
	op = opStatus{ID: "mcp", Title: "اكتشاف الإضافات (MCP)"}
	switch {
	case mRefreshing || mAt.IsZero():
		op.State = "running"
		op.Detail = "بيدور على الإضافات" + useDetail
	default:
		op.State = "done"
		op.Detail = fmt.Sprintf("لقى %d إضافة", mServers) + useDetail
		op.When = mAt.Format("15:04")
	}
	ops = append(ops, op)

	// continuous discovery of free models and add-ons
	g.scout.mu.Lock()
	scRun, scLast, scFinds := g.scout.Running, g.scout.LastRun, len(g.scout.Finds)
	g.scout.mu.Unlock()
	op = opStatus{ID: "scout", Title: "الاستكشاف المستمر"}
	switch {
	case scRun:
		op.State = "running"
		op.Detail = "بيدور على مصادر مجانية جديدة"
	case scLast == "":
		op.State = "idle"
		op.Detail = "أول جولة بعد دقيقتين من التشغيل"
	default:
		op.State = "done"
		op.Detail = fmt.Sprintf("آخر جولة لقت %d حاجة جديدة", scFinds)
		op.When = scLast
	}
	ops = append(ops, op)

	// company builds
	if g.Eng != nil {
		for _, r := range g.Eng.Snapshot() {
			st := r.Status
			if st == "waiting" {
				st = "running"
			}
			op = opStatus{ID: "run:" + r.Project, Title: "بناء مشروع " + r.Project, State: st, When: r.Updated}
			if r.Status == "running" {
				op.Progress = fmt.Sprintf("نقطة %d", r.Item)
				op.Detail = r.Role + " " + r.Model
			} else if r.Status == "paused" || r.Status == "blocked" {
				op.Detail = r.Text
			}
			ops = append(ops, op)
		}
	}
	// temp/cache cleanup: what the janitor removed, always visible
	g.mu.Lock()
	cl := g.lastCleanup
	g.mu.Unlock()
	op = opStatus{ID: "cleanup", Title: "تنضيف الملفات المؤقتة والكاش"}
	if cl.At == "" {
		op.State, op.Detail = "idle", "أول جولة بعد ٣٠ ثانية من التشغيل، وبعدها كل ٦ ساعات لوحدها"
	} else {
		op.State, op.When = "done", cl.At
		if cl.Files == 0 {
			op.Detail = "الجهاز نضيف، مفيش حاجة اتشالت"
		} else {
			op.Detail = fmt.Sprintf("شال %d ملف (%s)", cl.Files, mbString(cl.Bytes))
			if len(cl.Notes) > 0 {
				op.Detail += ": " + strings.Join(cl.Notes, "، ")
			}
		}
	}
	ops = append(ops, op)
	return ops
}

func (g *Gateway) registerOps(mux *http.ServeMux) {
	mux.HandleFunc("/api/ops", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"ops": g.opsSnapshot(), "now": time.Now().Format("15:04:05")})
	})
}
