package app

// C8: a system notification when a long task finishes. On Windows it tries a
// toast; anywhere else, or when the toast fails, it says so plainly and does
// nothing else (a neutral no-op, not an error).

import (
	"context"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// scNotifySend is swappable for tests.
var scNotifySend = scPlatformNotify

// scToastScript builds the PowerShell that raises one Windows toast.
func scToastScript(title, body string) string {
	esc := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "'", "''"), "\r", " ") }
	return "[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime] | Out-Null;" +
		"$t=[Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02);" +
		"$n=$t.GetElementsByTagName('text');" +
		"$n.Item(0).AppendChild($t.CreateTextNode('" + esc(title) + "')) | Out-Null;" +
		"$n.Item(1).AppendChild($t.CreateTextNode('" + esc(body) + "')) | Out-Null;" +
		"$toast=[Windows.UI.Notifications.ToastNotification]::new($t);" +
		"[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('Zaynox').Show($toast)"
}

// scPlatformNotify sends the real notification for this OS.
func scPlatformNotify(title, body string) (bool, string) {
	if runtime.GOOS != "windows" {
		return false, "الإشعارات على شاشة النظام متاحة على ويندوز بس. على النظام ده الإشعار بيتسجل في سجل التشغيل ومش بيظهر على الشاشة."
	}
	ps, err := exec.LookPath("powershell")
	if err != nil {
		return false, "powershell مش موجود، فإشعار الشاشة متوقف. الإشعار بيتسجل في سجل التشغيل."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := hiddenCommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-Command", scToastScript(title, body))
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return false, "إشعار ويندوز ماظهرش (" + redact(err.Error()) + ")، الإشعار بيتسجل في سجل التشغيل."
	}
	return true, "إشعار سطح المكتب ظهر"
}

// scNotifyLongTask notifies only when the task really ran long enough.
func scNotifyLongTask(title, body string, took, threshold time.Duration) (bool, string, bool) {
	if threshold <= 0 {
		threshold = 2 * time.Minute
	}
	if took < threshold {
		return false, "المهمة خلصت في " + took.Round(time.Second).String() + "، أقل من " + threshold.String() + " فمفيش إشعار.", false
	}
	ok, detail := scNotifySend(title, body)
	return ok, detail, true
}

func (g *Gateway) handleNotify(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		ok, detail := scNotifySend("تجربة إشعار", "ده إشعار تجريبي من البرنامج.")
		jsonOut(w, map[string]any{"supported": ok, "detail": detail, "os": runtime.GOOS})
		return
	}
	var in struct {
		Title       string `json:"title"`
		Body        string `json:"body"`
		TookSeconds int    `json:"took_seconds"`
		DryRun      bool   `json:"dry_run"`
	}
	if !readJSONBody(w, r, &in) {
		return
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "المهمة خلصت"
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		body = "خلصت المهمة اللي كانت شغالة."
	}
	if in.DryRun {
		jsonOut(w, map[string]any{"ok": true, "sent": false, "detail": "تجربة من غير إشعار حقيقي"})
		return
	}
	sent, detail, longEnough := scNotifyLongTask(title, body, time.Duration(in.TookSeconds)*time.Second, 2*time.Minute)
	jsonOut(w, map[string]any{"ok": sent, "sent": sent, "detail": detail, "long_task": longEnough})
}
