package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// masterKeyMu serializes master key creation. Without it two callers can race on
// a fresh data folder: one reads the file while the other is still writing it,
// the decrypt then fails and callers see an empty key (the intermittent
// "key not stored" flake in the suite).
var masterKeyMu sync.Mutex

func loadMasterKey(p Paths) ([]byte, error) {
	masterKeyMu.Lock()
	defer masterKeyMu.Unlock()
	// A partial file from an older crash or a non-atomic writer must not look
	// like a corrupt key forever: try once more before giving up.
	for attempt := 0; attempt < 2; attempt++ {
		b, err := os.ReadFile(p.MasterKey())
		if err == nil {
			if k, ok := decodeMasterKey(b); ok {
				return k, nil
			}
			if attempt == 0 {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			// z243: الملف موجود ومش مقروء (بلوب DPAPI من جهاز تاني، أو تالف).
			// بنحتفظ بالملف القديم باسم .bak، وبنبدأ مفتاح جديد: البرنامج يشتغل،
			// والمستخدم يتقاله إن المفاتيح القديمة مش هتنفع على الجهاز ده.
			_ = os.Rename(p.MasterKey(), p.MasterKey()+".bak")
			MasterKeyResetReason = "المفاتيح مربوطة بالجهاز. لو غيّرت الجهاز أو أعدت تثبيت ويندوز، لازم تدخل المفاتيح تاني. الملف القديم اتحفظ باسم master.key.bak."
			return createMasterKey(p)
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		return createMasterKey(p)
	}
	return nil, errors.New("master.key غير متاح")
}

func encrypt(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, nil), nil
}

func decrypt(key, data []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	if len(data) < g.NonceSize() {
		return nil, errors.New("ملف الحسابات تالف")
	}
	return g.Open(nil, data[:g.NonceSize()], data[g.NonceSize():], nil)
}

func (g *Gateway) saveAccounts() error {
	k, err := loadMasterKey(g.P)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(g.Accounts)
	enc, err := encrypt(k, b)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(g.P.Config(), 0o755); err != nil {
		return err
	}
	tmp := g.P.Accounts() + ".tmp"
	if err := os.WriteFile(tmp, enc, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.P.Accounts())
}

func (g *Gateway) loadAccounts() error {
	b, err := os.ReadFile(g.P.Accounts())
	if os.IsNotExist(err) {
		g.Accounts = nil
		return nil
	}
	if err != nil {
		return err
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return err
	}
	plain, err := decrypt(k, b)
	if err != nil {
		return err
	}
	return json.Unmarshal(plain, &g.Accounts)
}

// MasterKeyResetReason: آخر سبب لإعادة توليد مفتاح التشفير (فاضي لو مفيش).
// الشاشة بتقراه وتقوله للمستخدم بدل ما يفضل ساكت ومفاتيحه مش شغالة.
var MasterKeyResetReason string

// decodeMasterKey: يقبل الشكل القديم (hex) والشكل المحمي بـDPAPI.
func decodeMasterKey(b []byte) ([]byte, bool) {
	if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
		return k, true
	}
	const magic = "dpapi1:"
	if strings.HasPrefix(string(b), magic) {
		raw := b[len(magic):]
		if plain, err := dpapiUnprotect(raw); err == nil && len(plain) == 32 {
			return plain, true
		}
	}
	return nil, false
}

// encodeMasterKey: على ويندوز المفتاح بيتخزن محمي بـDPAPI. لو الحماية فشلت،
// بنرجع للشكل القديم بدل ما نمنع البرنامج من الشغل.
func encodeMasterKey(k []byte) []byte {
	if dpapiAvailable() {
		if blob, err := dpapiProtect(k); err == nil && len(blob) > 0 {
			return append([]byte("dpapi1:"), blob...)
		}
	}
	return []byte(hex.EncodeToString(k))
}

func createMasterKey(p Paths) ([]byte, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(p.MasterKey()), 0o700); err != nil {
		return nil, err
	}
	// Write to a temp file and rename, so no reader ever sees a half-written key.
	tmp := p.MasterKey() + ".tmp"
	if err := os.WriteFile(tmp, encodeMasterKey(k), 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, p.MasterKey()); err != nil {
		return nil, err
	}
	return k, nil
}
