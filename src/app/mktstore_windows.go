//go:build windows

package app

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modcrypt32    = windows.NewLazySystemDLL("crypt32.dll")
	modkernel32   = windows.NewLazySystemDLL("kernel32.dll")
	procProtect   = modcrypt32.NewProc("CryptProtectData")
	procUnprot    = modcrypt32.NewProc("CryptUnprotectData")
	procLocalFree = modkernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
}

func (b *dataBlob) bytes() []byte {
	if b.pbData == nil || b.cbData == 0 {
		return nil
	}
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

// mcProtect بيشفّر بصلاحية المستخدم الحالي على الجهاز (مفيش مفتاح في الكود).
func mcProtect(plain []byte) ([]byte, error) {
	var out dataBlob
	in := newBlob(plain)
	r, _, err := procProtect.Call(uintptr(unsafe.Pointer(in)), 0, 0, 0, 0, 0x1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("DPAPI: تعذر تشفير المفاتيح: " + err.Error())
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), nil
}

func mcUnprotect(enc []byte) ([]byte, error) {
	var out dataBlob
	in := newBlob(enc)
	r, _, err := procUnprot.Call(uintptr(unsafe.Pointer(in)), 0, 0, 0, 0, 0x1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("DPAPI: تعذر فك تشفير المفاتيح: " + err.Error())
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), nil
}
