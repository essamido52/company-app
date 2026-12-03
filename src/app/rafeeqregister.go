package app

// Rafeeq owner registration. Rafeeq is the friends' mini build: no owner
// phrase lives inside it (the phrase stays in Zaynox only), the machine is
// identified by its Device ID only, and approval comes from Zaynox.
//
// This file implements the Rafeeq side:
//   - register the owner: username + password, no phrase (password rules and
//     PBKDF2 verifier reused from owner.go, not reimplemented)
//   - bind the device: the issued owner token is tied to this install's
//     Device ID (deviceID() from friends.go)
//   - store the token in the existing encrypted store: encrypt/decrypt +
//     loadMasterKey from store.go, same scheme as the accounts file
//   - the endpoint a Zaynox install can call to approve this Rafeeq
//     (/api/lock/approve): it carries the signed approval code, verified by
//     verifyApproval (friends.go) against the baked public key
//
// All paths live under /api/lock/ so the existing rafeeqGate lets them
// through before approval. Nothing here changes the Zaynox owner flow or
// the existing lock/activate flow.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// rafeeqOwnerReg is data/rafeeq-owner.json: the verifier record. Like
// owner.json it holds no secret, only a PBKDF2 verifier and the Device ID
// the registration is bound to.
type rafeeqOwnerReg struct {
	Username string `json:"username"`
	Salt     string `json:"salt"`     // hex, password verifier salt
	Verifier string `json:"verifier"` // hex, PBKDF2(password, salt)
	Device   string `json:"device"`   // Device ID this owner is bound to
	Created  string `json:"created"`
}

// rafeeqOwnerToken is the secret part. It is never written as plain JSON:
// saveRafeeqToken encrypts it with the master key (store.go) into
// data/rafeeq-owner-token.enc.
type rafeeqOwnerToken struct {
	Token   string `json:"token"`  // hex, 32 random bytes
	Device  string `json:"device"` // Device ID the token is bound to
	Created string `json:"created"`
}

func (g *Gateway) rafeeqOwnerPath() string { return filepath.Join(g.P.Data(), "rafeeq-owner.json") }
func (g *Gateway) rafeeqTokenPath() string {
	return filepath.Join(g.P.Data(), "rafeeq-owner-token.enc")
}

func (g *Gateway) loadRafeeqOwner() (*rafeeqOwnerReg, error) {
	b, err := os.ReadFile(g.rafeeqOwnerPath())
	if err != nil {
		return nil, err
	}
	var o rafeeqOwnerReg
	return &o, json.Unmarshal(b, &o)
}

func (g *Gateway) saveRafeeqOwner(o *rafeeqOwnerReg) error {
	b, _ := json.MarshalIndent(o, "", "  ")
	return os.WriteFile(g.rafeeqOwnerPath(), b, 0o600)
}

// saveRafeeqToken writes the token through the existing encrypted store
// (loadMasterKey + encrypt from store.go), atomically like saveAccounts.
func (g *Gateway) saveRafeeqToken(tok *rafeeqOwnerToken) error {
	k, err := loadMasterKey(g.P)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(tok)
	enc, err := encrypt(k, b)
	if err != nil {
		return err
	}
	tmp := g.rafeeqTokenPath() + ".tmp"
	if err := os.WriteFile(tmp, enc, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.rafeeqTokenPath())
}

func (g *Gateway) loadRafeeqToken() (*rafeeqOwnerToken, error) {
	b, err := os.ReadFile(g.rafeeqTokenPath())
	if err != nil {
		return nil, err
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return nil, err
	}
	plain, err := decrypt(k, b)
	if err != nil {
		return nil, err
	}
	var tok rafeeqOwnerToken
	return &tok, json.Unmarshal(plain, &tok)
}

var rafeeqRegMu sync.Mutex

// registerRafeeqOwner runs once per install: username + password (no phrase -
// Rafeeq has no phrase in it), binds the registration and the issued token to
// this install's Device ID, and stores the token in the encrypted store.
func (g *Gateway) registerRafeeqOwner(username, password string) (*rafeeqDevice, error) {
	rafeeqRegMu.Lock()
	defer rafeeqRegMu.Unlock()
	if _, err := g.loadRafeeqOwner(); err == nil {
		return nil, errors.New("صاحب رفيق متسجل بالفعل على الجهاز ده")
	}
	if strings.TrimSpace(username) == "" {
		return nil, errors.New("اكتب اسم مستخدم")
	}
	if weak := passwordWeak(password); weak != "" {
		return nil, errors.New(weak)
	}
	d, err := g.deviceID()
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	verifier := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	o := &rafeeqOwnerReg{
		Username: strings.TrimSpace(username),
		Salt:     hex.EncodeToString(salt),
		Verifier: hex.EncodeToString(verifier),
		Device:   d.ID,
		Created:  time.Now().Format(time.RFC3339),
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	tok := &rafeeqOwnerToken{
		Token:   hex.EncodeToString(raw),
		Device:  d.ID,
		Created: o.Created,
	}
	if err := g.saveRafeeqToken(tok); err != nil {
		return nil, err
	}
	if err := g.saveRafeeqOwner(o); err != nil {
		return nil, err
	}
	return &d, nil
}

// unlockRafeeqOwner checks the password and returns the owner token from the
// encrypted store. The token only comes out on the same Device ID it was
// bound to: a copied data folder does not move ownership.
func (g *Gateway) unlockRafeeqOwner(password string) (string, error) {
	rafeeqRegMu.Lock()
	defer rafeeqRegMu.Unlock()
	o, err := g.loadRafeeqOwner()
	if err != nil {
		return "", errors.New("مفيش صاحب متسجل على الجهاز ده")
	}
	salt, _ := hex.DecodeString(o.Salt)
	verifier := pbkdf2([]byte(password), salt, pbkdfIter, 32)
	if hex.EncodeToString(verifier) != o.Verifier {
		return "", errors.New("الباسورد غلط")
	}
	d, err := g.deviceID()
	if err != nil {
		return "", err
	}
	if o.Device != d.ID {
		return "", errors.New("التسجيل ده متربط بجهاز تاني")
	}
	tok, err := g.loadRafeeqToken()
	if err != nil {
		return "", errors.New("ملف التوكن المشفر مش متاح أو تالف")
	}
	if tok.Device != d.ID {
		return "", errors.New("التوكن ده متربط بجهاز تاني")
	}
	return tok.Token, nil
}

// approveRafeeqFromZaynox stores a Zaynox approval for this install. It is the
// programmatic twin of /api/lock/activate: Zaynox (Mo's machine) calls it with
// the signed code instead of the friend pasting it. The code authenticates
// itself (Ed25519, bound to this Device ID and machine fingerprint), and the
// install must have a registered owner first. The approval is written to the
// same approval.json the existing gate reads, so approval state stays in one
// place.
func (g *Gateway) approveRafeeqFromZaynox(code string) (*rafeeqDevice, error) {
	if _, err := g.loadRafeeqOwner(); err != nil {
		return nil, errors.New("سجل صاحب الجهاز الأول، وبعدين Zaynox يوافق")
	}
	d, err := g.deviceID()
	if err != nil {
		return nil, err
	}
	if err := verifyApproval(code, d.ID, d.Machine); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(map[string]string{"code": code})
	if err := os.WriteFile(g.approvalPath(), b, 0o600); err != nil {
		return nil, err
	}
	return &d, nil
}

// registerRafeeqOwnerAPI wires the endpoints. Paths are under /api/lock/ so
// the Rafeeq gate passes them while the install is still locked.
func (g *Gateway) registerRafeeqOwnerAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/lock/owner/register", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Username, Password string }
		if !readJSONBody(w, r, &in) {
			return
		}
		d, err := g.registerRafeeqOwner(in.Username, in.Password)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]string{
			"ok":     "اتسجلت صاحب الجهاز ده",
			"device": d.ID,
			"note":   "ابعت الـ Device ID ده لـ Mo عشان Zaynox يوافق على جهازك. مفيش عبارة ملكية في رفيق، العبارة عند Mo بس.",
		})
	})
	mux.HandleFunc("/api/lock/owner/status", func(w http.ResponseWriter, r *http.Request) {
		d, _ := g.deviceID()
		o, err := g.loadRafeeqOwner()
		jsonOut(w, map[string]any{
			"registered": err == nil,
			"username": func() string {
				if err == nil {
					return o.Username
				}
				return ""
			}(),
			"device":   d.ID,
			"machine":  d.Machine,
			"approved": g.rafeeqApproved(),
		})
	})
	mux.HandleFunc("/api/lock/owner/unlock", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Password string }
		if !readJSONBody(w, r, &in) {
			return
		}
		tok, err := g.unlockRafeeqOwner(in.Password)
		if err != nil {
			writeErr(w, 403, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "اتفتح", "token": tok})
	})
	// The endpoint Zaynox calls to approve this Rafeeq install.
	mux.HandleFunc("/api/lock/approve", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code string }
		if !readJSONBody(w, r, &in) {
			return
		}
		d, err := g.approveRafeeqFromZaynox(in.Code)
		if err != nil {
			writeErr(w, 403, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "Zaynox وافق على الجهاز ده. أهلا بيك في رفيق", "device": d.ID})
	})
}
