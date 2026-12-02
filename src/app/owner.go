package app

// Owner registration and authority. Mo's design: first run registers a username
// and password; that makes him the owner. The signing key lives in the data
// folder sealed under his password, so copying the folder moves everything.
// Improved on top: the key is derived from a 16-word owner phrase shown once
// (the root of authority, never stored), signing new friends requires the
// phrase (not just the password), and 10 one-time recovery codes cover a
// forgotten password. Stdlib only: PBKDF2-HMAC-SHA256 (implemented here),
// AES-GCM, Ed25519, SHA-256.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// pbkdf2 derives a key, stdlib-only (RFC 2898, HMAC-SHA256).
func pbkdf2(password, salt []byte, iter, keyLen int) []byte {
	dk := make([]byte, 0, keyLen)
	for block := 1; len(dk) < keyLen; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := append([]byte{}, u...)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

const pbkdfIter = 210000

// ownerFile is data/owner.json. The private key is sealed; the phrase is never stored.
type ownerFile struct {
	Username       string   `json:"username"`
	Salt           string   `json:"salt"`     // hex, password verifier salt
	Verifier       string   `json:"verifier"` // hex, PBKDF2(password, salt)
	SealSalt       string   `json:"seal_salt"`
	SealedKey      string   `json:"sealed_key"` // base64: nonce || AES-GCM(ed25519 seed)
	PubKey         string   `json:"pub_key"`    // hex ed25519 public key (baked into Rafeeq builds)
	RecoveryHashes []string `json:"recovery"`   // sha256 hex of each one-time recovery code
	Created        string   `json:"created"`
	FailCount      int      `json:"fail_count"`
	LockedUntil    string   `json:"locked_until,omitempty"`
}

func (g *Gateway) ownerPath() string { return filepath.Join(g.P.Data(), "owner.json") }

func (g *Gateway) loadOwner() (*ownerFile, error) {
	b, err := os.ReadFile(g.ownerPath())
	if err != nil {
		return nil, err
	}
	var o ownerFile
	return &o, json.Unmarshal(b, &o)
}

func (g *Gateway) saveOwner(o *ownerFile) error {
	b, _ := json.MarshalIndent(o, "", "  ")
	return os.WriteFile(g.ownerPath(), b, 0o600) // authority file: owner-only
}

// ownerPhrase words: 256 distinct short English words (index = byte value).
var phraseWords = strings.Fields("able acid aged also area army atom aunt baby back bake bald ball band bank barn base bath bead beam bean bear beat beef bell belt bend bent best bike bird bite blow blue boat body boil bold bolt bond bone book boot born boss both bowl bulb bulk bull burn bush busy cage cake calm camp card care cart case cash cast cave cell chef chin chip city clam clay club coal coat code coil cold colt comb cook cool cope cord core cork corn cost crab crew crib crop crow cube curl cute daisy dark dart dash data dawn dead deaf deal dear debt deck deer desk dial dice diet dime dirt dish dive dock doll dome done door dose dove down drag draw drop drum duck duke dust duty each earn east easy echo edge face fact fail fair fall farm fast fate fear feed feel fell fern file fill film find fine fire firm fish fist five flag flat flea fled flew flip flow foam foil fold folk fond foot ford fork form fort foul four frog fuel full fund gain game gate gave gaze gear gift girl give glad glow glue goat goes gold golf gone good gown grab gray grid grim grin grow gulf gust hair half hall hand hard harm harp haste hawk heal heap hear heat heel held help herb herd hero hide high hike hill hint hire hold hole holy home hood hook hope horn host hour howl huge hull hunt hurt icon idea idle inch into")

func genOwnerPhrase() ([]string, []byte, error) {
	raw := make([]byte, 16) // 128-bit seed, one word per byte
	if _, err := rand.Read(raw); err != nil {
		return nil, nil, err
	}
	words := make([]string, len(raw))
	for i, b := range raw {
		words[i] = phraseWords[int(b)]
	}
	return words, raw, nil
}

func phraseToSeed(words []string) ([]byte, error) {
	if len(words) != 16 {
		return nil, errors.New("عبارة المالك 16 كلمة")
	}
	raw := make([]byte, 16)
	idx := map[string]int{}
	for i, w := range phraseWords {
		idx[w] = i
	}
	for i, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		v, ok := idx[w]
		if !ok {
			return nil, fmt.Errorf("كلمة مش من العبارة: %s", w)
		}
		raw[i] = byte(v)
	}
	seed := sha256.Sum256(append([]byte("zaynox-owner-v1"), raw...))
	return seed[:], nil
}

// sealKey encrypts the seed with a password-derived key (AES-GCM).
func sealKey(password string, seed []byte) (sealSaltHex, sealedB64 string, err error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	key := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	aes, err := aes.NewCipher(key)
	if err != nil {
		return "", "", err
	}
	gcm, err := cipher.NewGCM(aes)
	if err != nil {
		return "", "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", "", err
	}
	buf := append(append([]byte{}, nonce...), seed...)
	out := gcm.Seal(buf[:gcm.NonceSize()], nonce, buf[gcm.NonceSize():], nil)
	return hex.EncodeToString(salt), base32.StdEncoding.EncodeToString(out), nil
}

func unsealKey(password, sealSaltHex, sealedB64 string) ([]byte, error) {
	salt, err := hex.DecodeString(sealSaltHex)
	if err != nil {
		return nil, err
	}
	blob, err := base32.StdEncoding.DecodeString(sealedB64)
	if err != nil {
		return nil, err
	}
	key := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	aes, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(aes)
	if err != nil {
		return nil, err
	}
	if len(blob) < gcm.NonceSize()+1 {
		return nil, errors.New("المفتاح المختوم تالف")
	}
	return gcm.Open(nil, blob[:gcm.NonceSize()], blob[gcm.NonceSize():], nil)
}

var ownerMu sync.Mutex

// registerOwner runs once: username + password, returns the phrase (shown once)
// and the one-time recovery codes.
func (g *Gateway) registerOwner(username, password string) (phrase []string, recovery []string, err error) {
	ownerMu.Lock()
	defer ownerMu.Unlock()
	if _, err := g.loadOwner(); err == nil {
		return nil, nil, errors.New("المالك متسجل بالفعل")
	}
	if strings.TrimSpace(username) == "" {
		return nil, nil, errors.New("اكتب اسم مستخدم")
	}
	if weak := passwordWeak(password); weak != "" {
		return nil, nil, errors.New(weak)
	}
	phrase, raw, err := genOwnerPhrase()
	if err != nil {
		return nil, nil, err
	}
	seed := sha256.Sum256(append([]byte("zaynox-owner-v1"), raw...))
	priv := ed25519.NewKeyFromSeed(seed[:])
	salt := make([]byte, 16)
	rand.Read(salt)
	verifier := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	sealSalt, sealed, err := sealKey(password, seed[:])
	if err != nil {
		return nil, nil, err
	}
	recovery = make([]string, 10)
	hashes := make([]string, 10)
	for i := range recovery {
		b := make([]byte, 8)
		rand.Read(b)
		recovery[i] = hex.EncodeToString(b)
		h := sha256.Sum256([]byte("recovery:" + recovery[i]))
		hashes[i] = hex.EncodeToString(h[:])
	}
	o := &ownerFile{
		Username: username, Salt: hex.EncodeToString(salt), Verifier: hex.EncodeToString(verifier),
		SealSalt: sealSalt, SealedKey: sealed, PubKey: hex.EncodeToString(priv.Public().(ed25519.PublicKey)),
		RecoveryHashes: hashes, Created: time.Now().Format(time.RFC3339),
	}
	if err := g.saveOwner(o); err != nil {
		return nil, nil, err
	}
	return phrase, recovery, nil
}

func passwordWeak(pw string) string {
	if len(pw) < 12 {
		return "الباسورد لازم 12 حرف على الأقل (ده مفتاح كل البرامج)"
	}
	classes := 0
	for _, test := range []func(rune) bool{
		func(r rune) bool { return r >= 'a' && r <= 'z' },
		func(r rune) bool { return r >= 'A' && r <= 'Z' },
		func(r rune) bool { return r >= '0' && r <= '9' },
		func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
		},
	} {
		if strings.IndexFunc(pw, test) >= 0 {
			classes++
		}
	}
	if classes < 3 {
		return "الباسورد محتاج 3 أنواع على الأقل: حروف صغيرة وكبيرة وأرقام ورموز"
	}
	return ""
}

// unlockOwner checks the password and returns the unsealed seed (for signing).
// Lockout: 5 failures lock for 10 minutes.
func (g *Gateway) unlockOwner(password string) ([]byte, error) {
	ownerMu.Lock()
	defer ownerMu.Unlock()
	o, err := g.loadOwner()
	if err != nil {
		return nil, errors.New("مفيش مالك متسجل")
	}
	if o.LockedUntil != "" {
		if t, err := time.Parse(time.RFC3339, o.LockedUntil); err == nil && time.Now().Before(t) {
			return nil, fmt.Errorf("مقفول مؤقتا بعد محاولات غلط، جرب بعد %s", t.Format("15:04"))
		}
	}
	salt, _ := hex.DecodeString(o.Salt)
	verifier := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	if hex.EncodeToString(verifier) != o.Verifier {
		o.FailCount++
		if o.FailCount >= 5 {
			o.LockedUntil = time.Now().Add(10 * time.Minute).Format(time.RFC3339)
			o.FailCount = 0
		}
		g.saveOwner(o)
		return nil, errors.New("الباسورد غلط")
	}
	o.FailCount, o.LockedUntil = 0, ""
	g.saveOwner(o)
	return unsealKey(password, o.SealSalt, o.SealedKey)
}

// resealWithPhrase resets the password using recovery code + owner phrase.
func (g *Gateway) resealWithPhrase(code string, phraseWords []string, newPassword string) error {
	ownerMu.Lock()
	defer ownerMu.Unlock()
	o, err := g.loadOwner()
	if err != nil {
		return errors.New("مفيش مالك متسجل")
	}
	if weak := passwordWeak(newPassword); weak != "" {
		return errors.New(weak)
	}
	h := sha256.Sum256([]byte("recovery:" + strings.TrimSpace(code)))
	hit := -1
	for i, rh := range o.RecoveryHashes {
		if rh == hex.EncodeToString(h[:]) {
			hit = i
			break
		}
	}
	if hit < 0 {
		return errors.New("رمز الاسترجاع غلط أو مستخدم قبل كده")
	}
	seed, err := phraseToSeed(phraseWords)
	if err != nil {
		return err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	if hex.EncodeToString(priv.Public().(ed25519.PublicKey)) != o.PubKey {
		return errors.New("العبارة مش بتاعة المالك ده")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	verifier := pbkdf2([]byte(newPassword), salt, pbkdfIter, 32)
	sealSalt, sealed, err := sealKey(newPassword, seed)
	if err != nil {
		return err
	}
	o.Salt, o.Verifier = hex.EncodeToString(salt), hex.EncodeToString(verifier)
	o.SealSalt, o.SealedKey = sealSalt, sealed
	o.RecoveryHashes = append(o.RecoveryHashes[:hit], o.RecoveryHashes[hit+1:]...)
	o.LockedUntil, o.FailCount = "", 0
	return g.saveOwner(o)
}

// signWithPhrase derives the key from the owner phrase and signs. This is the
// friend-approval path: it needs the phrase, never just the password.
func (g *Gateway) signWithPhrase(phraseWords []string, payload string) (string, error) {
	o, err := g.loadOwner()
	if err != nil {
		return "", errors.New("مفيش مالك متسجل")
	}
	seed, err := phraseToSeed(phraseWords)
	if err != nil {
		return "", err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	if hex.EncodeToString(priv.Public().(ed25519.PublicKey)) != o.PubKey {
		return "", errors.New("العبارة مش بتاعة المالك ده")
	}
	sig := ed25519.Sign(priv, []byte(payload))
	return base32.StdEncoding.EncodeToString(sig), nil
}

func (g *Gateway) registerOwnerAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/owner/status", func(w http.ResponseWriter, r *http.Request) {
		o, err := g.loadOwner()
		jsonOut(w, map[string]any{
			"registered": err == nil,
			"username": func() string {
				if err == nil {
					return o.Username
				}
				return ""
			}(),
			"pub_key": func() string {
				if err == nil {
					return o.PubKey
				}
				return ""
			}(),
		})
	})
	mux.HandleFunc("/api/owner/register", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password string }
		if !readJSONBody(w, r, &in) {
			return
		}
		phrase, recovery, err := g.registerOwner(in.Username, in.Password)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		// shown exactly once; the app never stores the phrase
		jsonOut(w, map[string]any{"phrase": phrase, "recovery": recovery, "warning": "اكتب العبارة ورموز الاسترجاع على ورق واحفظهم. مش هيظهروا تاني أبدا، ومن غيرهم ومن غير الباسورد ملكيتك ضايعة."})
	})
	mux.HandleFunc("/api/owner/unlock", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Password string }
		if !readJSONBody(w, r, &in) {
			return
		}
		if _, err := g.unlockOwner(in.Password); err != nil {
			writeErr(w, 403, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "اتفتح"})
	})
	mux.HandleFunc("/api/owner/reset", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Code, NewPassword string
			Phrase            []string
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		if err := g.resealWithPhrase(in.Code, in.Phrase, in.NewPassword); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "الباسورد اتغير، والمفتاح زي ما هو"})
	})
}
