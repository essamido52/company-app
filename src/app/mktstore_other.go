//go:build !windows

package app

import "errors"

// على غير ويندوز مفيش DPAPI، فبنرفض الحفظ بدل ما نكتب المفاتيح مكشوفة على القرص.
func mcProtect(plain []byte) ([]byte, error) {
	return nil, errors.New("الحفظ المشفّر بيشتغل على ويندوز بس (DPAPI) — على النظام ده المفاتيح مش بتتخزن")
}

func mcUnprotect(enc []byte) ([]byte, error) {
	return nil, errors.New("الحفظ المشفّر بيشتغل على ويندوز بس (DPAPI)")
}
