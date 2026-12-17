package app

// z274: التستات اللي بتقيس وجود أو غياب أداة خارجية (whisper.cpp هنا) لازم
// تفرض الحالة بنفسها، مش تستنى إن جهاز التشغيل نضيف. الجهاز اللي فيه المحرك
// متسطّب كان بيكسر تستات «مفيش محرك»، والجهاز النضيف بيكسر العكس.

import (
	"path/filepath"
	"testing"
)

// noWhisperEnv بيفرض حالة «مفيش محرك أوفلاين ومفيش موديل» على العملية دي،
// مهما كان متسطّب على الجهاز: المسارات بتتظبط على ملفات مش موجودة.
func noWhisperEnv(t *testing.T) {
	t.Helper()
	miss := filepath.Join(t.TempDir(), "missing")
	for _, k := range []string{"COMPANYAPP_WHISPER", "ZAYNOX_WHISPER"} {
		t.Setenv(k, miss+"-cli")
	}
	for _, k := range []string{"COMPANYAPP_WHISPER_MODEL", "ZAYNOX_WHISPER_MODEL"} {
		t.Setenv(k, miss+"-model")
	}
}

// bundleModelOnly بيمنع موديل البيئة عشان التست يستخدم موديل الباندل اللي
// هو حاطّه بنفسه (حجم وبصمة وهميين). من غيره، جهاز فيه COMPANYAPP_WHISPER_MODEL
// بيخلّي التست يشوف موديل تاني غير اللي جهّزه.
func bundleModelOnly(t *testing.T) {
	t.Helper()
	miss := filepath.Join(t.TempDir(), "missing")
	for _, k := range []string{"COMPANYAPP_WHISPER_MODEL", "ZAYNOX_WHISPER_MODEL"} {
		t.Setenv(k, miss+"-model")
	}
}
