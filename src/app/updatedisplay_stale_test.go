// لوحة التحديث كانت بتقول «آخر تثبيت فشل» ووقت الفشل أقدم من وقت التثبيت اللي نجح بعده.
// صاحب البرنامج قراها «مفيش حاجة بتتنفذ». الحالة لازم تتعرض من آخر نتيجة فعلية.

package app

import (
	"strings"
	"testing"
	"time"
)

func updateOp(t *testing.T, g *Gateway) opStatus {
	t.Helper()
	for _, o := range g.opsSnapshot() {
		if o.ID == "update" {
			return o
		}
	}
	t.Fatal("مفيش صف تحديث في اللوحة")
	return opStatus{}
}

func TestAnOldInstallFailureIsNotShownAsTheCurrentState(t *testing.T) {
	g := testGW(t)
	failAt := time.Date(2026, 12, 6, 16, 37, 0, 0, time.Local)
	okAt := failAt.Add(9 * time.Minute) // the install that landed after it

	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "فشل التثبيت: context deadline exceeded", failAt
	g.appliedVersion, g.appliedAt = "native-win-60", okAt
	g.lastUpdate = UpdateInfo{Latest: "native-win-60", CheckedAt: "16:50"}
	g.mu.Unlock()

	o := updateOp(t, g)
	if strings.Contains(o.Detail, "آخر تثبيت 16:37: فشل التثبيت") {
		t.Fatalf("لسه بيعرض الفشل القديم كأنه آخر تثبيت: %s", o.Detail)
	}
	if !strings.Contains(o.Detail, "وبعدها اتثبت native-win-60 الساعة 16:46") {
		t.Fatalf("لازم يقول إن التثبيت اللي بعده نجح: %s", o.Detail)
	}
}

func TestAFailureIsStillTheStateWhenNothingLandedAfterIt(t *testing.T) {
	g := testGW(t)
	failAt := time.Date(2026, 12, 6, 16, 37, 0, 0, time.Local)
	g.mu.Lock()
	g.lastApply, g.lastApplyAt = "فشل التثبيت: context deadline exceeded", failAt
	g.appliedVersion, g.appliedAt = "native-win-59", failAt.Add(-48*time.Hour)
	g.lastUpdate = UpdateInfo{Latest: "native-win-60", CheckedAt: "16:50"}
	g.mu.Unlock()

	o := updateOp(t, g)
	if !strings.Contains(o.Detail, "فشل التثبيت") || !strings.Contains(o.Detail, "16:37") {
		t.Fatalf("الفشل هو آخر حاجة حصلت، لازم يظهر: %s", o.Detail)
	}
}
