//go:build !windows

package app

// z243: بره ويندوز مفيش DPAPI. نفس واجهة الدوال موجودة، والسلوك زي الأول
// (مفتاح في ملف بصلاحيات 600) — والرسالة للمستخدم بتقول إن الحماية الكاملة على ويندوز.

func dpapiProtect(plain []byte) ([]byte, error) { return plain, nil }

func dpapiUnprotect(blob []byte) ([]byte, error) { return blob, nil }

func dpapiAvailable() bool { return false }
