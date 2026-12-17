package app

// z276: تبديل النسخة كان بيعتبر نفسه ناجح وهو مش ناجح:
//   - قتل المحرك القديم كان مقارنة حساسة لحالة الحروف (StartsWith) وبيفشل مع
//     الشكل المختصر (RUNNER~1) وبادئة \\?\، فالمحرك القديم بيعيش ويمسك البورت.
//   - النافذة الجديدة كانت تبدأ على 8787 دايمًا، فلو البرنامج كان على بورت تاني
//     اللي بيراقب البورت القديم بيفضل يشوف المحرك القديم.
//   - النجاح كان بيتقاس بـGet-Process -Name Zaynox، فأي عملية بالاسم ده تكفي.
//
// التستات دي بتقرا السكربت اللي بيتولّد فعلًا (نفس الدالة اللي بتكتب الملف على
// ويندوز) وبتتأكد إن كل ضمانة موجودة، وإن القديم مش موجود. الإثبات النهائي على
// ويندوز هو جوب swap في الـCI.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// z276Script بيولّد سكربت التبديل لمجلد تثبيت ومجلد تجهيز فيهما رقم نسخة.
func z276Script(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	install := filepath.Join(root, "Zaynox")
	staging := filepath.Join(root, "Zaynox.new")
	for _, d := range []string{install, staging, filepath.Join(install, "_internal")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(staging, stagedVersionFile), []byte("native-win-300-test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bat, err := writeSwapScript(install, staging, filepath.Join(install, "Zaynox.exe"))
	if err != nil {
		t.Fatalf("مقدرتش أكتب سكربت التبديل: %v", err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	// السكربتات اللي السكربت بينادي عليها بتتكتب جانب الفحص، وبنقراها كلها:
	// الضمانات نصها في الـbat ونصها في الـps1.
	all := string(b)
	for _, ps := range []string{swapKillScriptPath(), swapVersionScriptPath()} {
		if pb, err := os.ReadFile(ps); err == nil {
			all += "\r\n" + string(pb)
		}
	}
	return all, install, staging
}

// الضمانة 1: القتل بالمسار المطبّع، ومالك البورت، ومن غير المقارنة القديمة.
func TestZ276SwapKillsTheOldEngineByNormalizedPath(t *testing.T) {
	bat, install, _ := z276Script(t)
	for _, want := range []string{
		"Zaynox-swap-kill.ps1",       // السكربت اللي بيقتل
		"$env:SWAPKILLINSTALL",       // مجلد التثبيت بيتقرا من البيئة
		"$env:SWAPKILLPORT",          // والبورت كمان
		"Get-NetTCPConnection",       // مالك البورت بالـPID
		`StartsWith('\\?\')`,         // بادئة \\?\ بتتشال
		`TrimEnd('\')`,               // الشرطة الأخيرة بتتشال
		"ToLowerInvariant",           // المقارنة غير حساسة لحالة الحروف
		"Scripting.FileSystemObject", // الشكل المختصر RUNNER~1
		"outside the install folder", // عملية حد تاني ما تتقتلش
	} {
		if !strings.Contains(bat, want) {
			t.Fatalf("سكربت التبديل مافيهوش %q", want)
		}
	}
	// المقارنة القديمة لازم تكون اختفت
	for _, bad := range []string{
		"$x.Path.StartsWith('" + install,
		"Get-Process -Name Zaynox",
	} {
		if strings.Contains(bat, bad) {
			t.Fatalf("لسه فيه المقارنة القديمة %q", bad)
		}
	}
}

// الضمانة 2: النافذة الجديدة تبدأ على نفس البورت اللي البرنامج كان شغال عليه.
func TestZ276SwapStartsTheNewBuildOnTheSamePort(t *testing.T) {
	t.Setenv("COMPANYAPP_PORT", "8799")
	bat, _, _ := z276Script(t)
	if !strings.Contains(bat, "Zaynox.exe\" --port 8799") {
		t.Fatalf("النافذة الجديدة مش بتبدأ على نفس البورت (8799):\n%s", z276Grep(bat, "start "))
	}
	if strings.Contains(bat, "start \"\" \""+`Zaynox.exe"`+"\"\r\n") {
		t.Fatalf("فيه سطر بدء من غير بورت")
	}
	// والاسترجاع كمان بيرجع القديمة على نفس البورت
	if n := strings.Count(bat, "--port 8799"); n < 2 {
		t.Fatalf("البورت متبعت في %d سطر بس، لازم في البدء والاسترجاع", n)
	}
}

// الضمانة 3: النجاح بالنسخة اللي بترد، والفشل بيروح للاسترجاع.
func TestZ276SwapConfirmsTheNewVersionOrRollsBack(t *testing.T) {
	bat, _, _ := z276Script(t)
	for _, want := range []string{
		"Zaynox-swap-version.ps1",
		"$env:SWAPWANTVER",
		"/api/version",
		"backend_version",
		"if errorlevel 1 goto rollback",
		"the staged version is the one answering",
		"native-win-300-test", // رقم النسخة اللي في مجلد التجهيز
	} {
		if !strings.Contains(bat, want) {
			t.Fatalf("سكربت التبديل مافيهوش %q", want)
		}
	}
}

// فحص النسخة نفسه: بيقارن version بالمطلوب، وبيقبل المحرك غير المسمّى،
// وبيرفض محرك مبني بنسخة تانية.
func TestZ276VersionCheckScriptRefusesADifferentEngine(t *testing.T) {
	for _, want := range []string{
		"$env:SWAPWANTPORT", "$env:SWAPWANTVER", "$env:SWAPDEFAULTVER",
		"Invoke-RestMethod", "version", "backend_version",
		"exit 1", "exit 0", "no version is recorded for the staged bundle",
	} {
		if !strings.Contains(swapVersionScript, want) {
			t.Fatalf("فحص النسخة مافيهوش %q", want)
		}
	}
	// المحرك غير المسمّى (الافتراضي) مايفشلش التبديل، والمسمّى الغلط يفشله
	if !strings.Contains(swapVersionScript, "-ne $default") {
		t.Fatalf("فحص النسخة مش بيستثني المحرك غير المسمّى")
	}
}

// باكدج من غير رقم نسخة (مش من عندنا): بيتجرّب زي الأول، بس الحكم يفضل بالنسخة:
// لازم اللي بيرد يقول نسخة غير اللي إحنا بنستبدلها. مفيش اعتماد على اسم عملية.
func TestZ276SwapWithoutALabelStillJudgesByVersion(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, "Zaynox")
	staging := filepath.Join(root, "Zaynox.new")
	for _, d := range []string{install, staging} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bat, err := writeSwapScript(install, staging, filepath.Join(install, "Zaynox.exe"))
	if err != nil {
		t.Fatalf("باكدج من غير رقم نسخة لازم يتجرّب زي الأول: %v", err)
	}
	b, err := os.ReadFile(bat)
	if err != nil {
		t.Fatal(err)
	}
	all := string(b)
	pb, err := os.ReadFile(swapVersionScriptPath())
	if err != nil {
		t.Fatal(err)
	}
	all += "\r\n" + string(pb)
	for _, want := range []string{
		`set "SWAPREPLACING=`, // النسخة اللي بنستبدلها
		"$env:SWAPREPLACING",  // وفحص النسخة بيقراها
		"the engine answering is not the one being replaced",
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("الباكدج من غير رقم نسخة مافيهوش %q", want)
		}
	}
}

// z276b: الملف اللي النافذة بتقرا منه النسخة لازم يوصل مجلد التثبيت بنفسه،
// مش بالوايلدكارد. والفحص بيقيس نسخة المحرك (backend_version) + الملف، لأن
// هارنس الـCI بيبني الباك-إند بس والنافذة بتفضل بنسختها القديمة.
func TestZ276SwapCopiesTheVersionLabelAndChecksTheEngine(t *testing.T) {
	bat, install, staging := z276Script(t)
	for _, want := range []string{
		`copy /Y "` + filepath.Join(staging, stagedVersionFile) + `" "` + filepath.Join(install, stagedVersionFile) + `"`,
		"copying the version label",
	} {
		if !strings.Contains(bat, want) {
			t.Fatalf("سكربت التبديل مافيهوش نسخ صريح لملف النسخة (%q)", want)
		}
	}
	// الفحص: الحكم على نسخة المحرك + الملف، ونسخة النافذة للمعلومة بس
	for _, want := range []string{
		"backend_version",
		"InstalledLabel",
		".zaynox-version",
		"the new engine is answering and the install label says the staged version",
		"the engine is the new one but the install label is wrong",
	} {
		if !strings.Contains(swapVersionScript, want) {
			t.Fatalf("فحص النسخة مافيهوش %q", want)
		}
	}
	if strings.Contains(swapVersionScript, "if ($got -eq $want)") {
		t.Fatalf("الفحص لسه بيحكم بنسخة النافذة")
	}
}

// مخرجات خطوات القتل/الفحص بتتنقل للوج بعد ما تخلص، عشان الكتابة المباشرة
// على اللوج من جوه PowerShell بترمي IOException واللوج بيبقى ناقص.
func TestZ276SwapStepsDoNotWriteTheLogFromInsidePowerShell(t *testing.T) {
	bat, _, _ := z276Script(t)
	for _, line := range strings.Split(bat, "\r\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "del ") {
			continue // تنضيف الملفات مش تشغيل الخطوة
		}
		if strings.Contains(line, "Zaynox-swap-kill.ps1") || strings.Contains(line, "Zaynox-swap-version.ps1") {
			if strings.Contains(line, ">> \"") && !strings.Contains(line, "type \"") {
				t.Fatalf("سطر بينادي سكربت وبيوجّه خرجه على اللوج مباشرة: %s", line)
			}
		}
	}
	if !strings.Contains(bat, "type \"") || !strings.Contains(bat, "Zaynox-swap-step.out") {
		t.Fatalf("مفيش نقل لمخرجات الخطوات للوج")
	}
}

func z276Grep(s, prefix string) string {
	var out []string
	for _, ln := range strings.Split(s, "\r\n") {
		if strings.Contains(ln, prefix) {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}
