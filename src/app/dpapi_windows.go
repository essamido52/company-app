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

// dpapiEntropy: نص ثابت (مش سر) بيربط البلوب بالتطبيق نفسه. بلوب اتعمل بـentropy
// مختلف، أو من غير entropy، مايتفكش هنا — وده اللي بيخلي «بلوب مش بتاعنا» حالة
// قابلة للقياس بدل ما تكون كلام.
var dpapiEntropy = []byte("zaynox.masterkey.v1")

func entropyBlob() *windows.DataBlob {
	e := dpapiEntropy
	return &windows.DataBlob{Size: uint32(len(e)), Data: &e[0]}
}

func dpapiProtect(plain []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(plain)), Data: &plain[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, entropyBlob(), 0, nil, 0, &out); err != nil {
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
	if err := windows.CryptUnprotectData(&in, nil, entropyBlob(), 0, nil, 0, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := make([]byte, out.Size)
	copy(buf, unsafe.Slice(out.Data, out.Size))
	return buf, nil
}

// dpapiAvailable: على ويندوز الحماية موجودة دايماً.
func dpapiAvailable() bool { return true }
