//go:build windows

package app

// z243: مفتاح التشفير (master.key) مربوط بالجهاز عن طريق DPAPI.
// الثمن الحقيقي: لو الفولدر اتنسخ على جهاز تاني، المفاتيح ماتنفعش — والمستخدم
// لازم يعرف ده بالكلام، مش يتفاجئ.

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errDPAPIFailed = errors.New("dpapi: فشل")

func dpapiProtect(plain []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

func dpapiUnprotect(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errDPAPIFailed
	}
	in := windows.DataBlob{Size: uint32(len(blob)), Data: &blob[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

// dpapiAvailable: على ويندوز الحماية موجودة دايماً.
func dpapiAvailable() bool { return true }
