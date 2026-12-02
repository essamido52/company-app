package app

// Friends approval (Zaynox side): Mo approves each Rafeeq install. A friend's
// Rafeeq shows a device ID bound to that machine's fingerprint; Mo pastes it
// here with the friend's name and his owner phrase; the app signs an approval
// code. Revocations ride the next Rafeeq release. Codes are Ed25519 signatures,
// unforgeable without the phrase.

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type friendApproval struct {
	Device  string `json:"device"`
	Machine string `json:"machine"` // fingerprint hash the approval is bound to
	Name    string `json:"name"`
	Date    string `json:"date"`
	Code    string `json:"code"` // the full approval code given to the friend
	Revoked bool   `json:"revoked,omitempty"`
}

func (g *Gateway) friendsPath() string { return filepath.Join(g.P.Data(), "friends.json") }

func (g *Gateway) loadFriends() []friendApproval {
	b, err := os.ReadFile(g.friendsPath())
	if err != nil {
		return nil
	}
	var f []friendApproval
	json.Unmarshal(b, &f)
	return f
}

func (g *Gateway) saveFriends(f []friendApproval) error {
	b, _ := json.MarshalIndent(f, "", "  ")
	return os.WriteFile(g.friendsPath(), b, 0o600)
}

// approveFriend signs an approval for one device, proving ownership with the phrase.
func (g *Gateway) approveFriend(device, machine, name string, phrase []string) (string, error) {
	device = strings.ToLower(strings.TrimSpace(device))
	machine = strings.ToLower(strings.TrimSpace(machine))
	if len(device) < 16 || len(machine) < 16 {
		return "", errors.New("الـ Device ID أو بصمة الجهاز مش كاملة")
	}
	if strings.TrimSpace(name) == "" {
		return "", errors.New("اكتب اسم الصاحب")
	}
	payload := "rafeeq-approval|v1|" + device + "|" + machine
	sig, err := g.signWithPhrase(phrase, payload)
	if err != nil {
		return "", err
	}
	code := base32.StdEncoding.EncodeToString([]byte(payload)) + "." + sig
	f := g.loadFriends()
	for _, a := range f {
		if a.Device == device && a.Machine == machine && !a.Revoked {
			return "", errors.New("الجهاز ده متوافق عليه بالفعل (" + a.Name + ")")
		}
	}
	f = append(f, friendApproval{Device: device, Machine: machine, Name: name, Date: time.Now().Format("2006-01-02"), Code: code})
	if err := g.saveFriends(f); err != nil {
		return "", err
	}
	return code, nil
}

func (g *Gateway) registerFriendsAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/friends/list", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			friendApproval
			Code string `json:"-"` // codes never re-shown; Mo has them in his chat with the friend
		}
		var out []row
		for _, a := range g.loadFriends() {
			out = append(out, row{friendApproval: a})
		}
		jsonOut(w, map[string]any{"friends": out})
	})
	mux.HandleFunc("/api/friends/approve", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Device, Machine, Name string
			Phrase                []string
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		code, err := g.approveFriend(in.Device, in.Machine, in.Name, in.Phrase)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		jsonOut(w, map[string]string{"code": code, "note": "ابعت الكود ده لصاحبك. مش هيظهر هنا تاني، لكن تقدر تعمل واحد جديد لنفس الجهاز بعد الإلغاء."})
	})
	mux.HandleFunc("/api/friends/revoke", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Device string
			Phrase []string
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		// revoking also needs the phrase: it changes who can run Rafeeq
		if _, err := g.signWithPhrase(in.Phrase, "revoke-check|"+in.Device); err != nil {
			writeErr(w, 403, err.Error())
			return
		}
		f := g.loadFriends()
		found := false
		for i := range f {
			if f[i].Device == strings.ToLower(strings.TrimSpace(in.Device)) && !f[i].Revoked {
				f[i].Revoked = true
				found = true
			}
		}
		if !found {
			writeErr(w, 404, "مفيش موافقة بالـ ID ده")
			return
		}
		if err := g.saveFriends(f); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "اتلغت. هتتنفذ على جهاز صاحبك مع أول تحديث لرفيق."})
	})
	// revoked list, consumed by Rafeeq update checks (and importable manually)
	mux.HandleFunc("/api/friends/revocations", func(w http.ResponseWriter, r *http.Request) {
		var revoked []string
		for _, a := range g.loadFriends() {
			if a.Revoked {
				revoked = append(revoked, a.Device)
			}
		}
		jsonOut(w, map[string]any{"revoked": revoked})
	})
}

// ---- Rafeeq side: the gate ----

// ApprovalPubKey is baked into Rafeeq builds:
//
//	-ldflags "-X companyapp/app.ApprovalPubKey=<hex from Zaynox /api/owner/status>"
var ApprovalPubKey = ""

type rafeeqDevice struct {
	ID      string `json:"id"`
	Machine string `json:"machine"`
}

func (g *Gateway) devicePath() string { return filepath.Join(g.P.Data(), "device.json") }

// deviceID returns this install's stable random ID and the machine fingerprint.
func (g *Gateway) deviceID() (rafeeqDevice, error) {
	if b, err := os.ReadFile(g.devicePath()); err == nil {
		var d rafeeqDevice
		if json.Unmarshal(b, &d) == nil && d.ID != "" {
			d.Machine = machineFingerprint()
			return d, nil
		}
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return rafeeqDevice{}, err
	}
	d := rafeeqDevice{ID: hex.EncodeToString(raw), Machine: machineFingerprint()}
	b, _ := json.Marshal(d)
	if err := os.WriteFile(g.devicePath(), b, 0o600); err != nil {
		return rafeeqDevice{}, err
	}
	return d, nil
}

// verifyApproval checks a code against the baked public key and this machine.
func verifyApproval(code, device, machine string) error {
	parts := strings.Split(strings.TrimSpace(code), ".")
	if len(parts) != 2 {
		return errors.New("الكود مش كامل: لازم الجزأين بنقطة بينهم")
	}
	payload, err := base32.StdEncoding.DecodeString(strings.ToUpper(parts[0]))
	if err != nil {
		return errors.New("الجزء الأول من الكود مش مقروء")
	}
	sig, err := base32.StdEncoding.DecodeString(strings.ToUpper(parts[1]))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("التوقيع مش مقروء")
	}
	pub, err := hex.DecodeString(ApprovalPubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("النسخة دي مفيهاش مفتاح تحقق، مش مخصصة للتوزيع")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), payload, sig) {
		return errors.New("التوقيع مش صحيح، الكود مش من Mo")
	}
	fields := strings.Split(string(payload), "|")
	if len(fields) != 4 || fields[0] != "rafeeq-approval" || fields[1] != "v1" {
		return errors.New("محتوى الكود مش مفهوم")
	}
	if fields[2] != device {
		return errors.New("الكود ده لجهاز تاني")
	}
	if fields[3] != machineFingerprint() {
		return errors.New("الكود ده لجهاز صاحبك بس، بصمة الجهاز ده مختلفة. لو نقلت الجهاز اطلب موافقة جديدة من Mo")
	}
	return nil
}

func (g *Gateway) approvalPath() string { return filepath.Join(g.P.Data(), "approval.json") }

func (g *Gateway) rafeeqApproved() bool {
	if ApprovalPubKey == "" {
		return false
	}
	b, err := os.ReadFile(g.approvalPath())
	if err != nil {
		return false
	}
	var a struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(b, &a) != nil {
		return false
	}
	d, err := g.deviceID()
	if err != nil {
		return false
	}
	return verifyApproval(a.Code, d.ID, d.Machine) == nil && !g.deviceRevoked(d.ID)
}

// deviceRevoked checks the revocation list that arrives with updates.
func (g *Gateway) deviceRevoked(id string) bool {
	b, err := os.ReadFile(filepath.Join(g.P.Data(), "revoked.json"))
	if err != nil {
		return false
	}
	var r struct {
		Revoked []string `json:"revoked"`
	}
	if json.Unmarshal(b, &r) != nil {
		return false
	}
	for _, x := range r.Revoked {
		if x == id {
			return true
		}
	}
	return false
}

func (g *Gateway) registerRafeeqGate(mux *http.ServeMux) {
	mux.HandleFunc("/api/lock/status", func(w http.ResponseWriter, r *http.Request) {
		d, _ := g.deviceID()
		jsonOut(w, map[string]any{
			"approved": g.rafeeqApproved(),
			"device":   d.ID,
			"machine":  d.Machine,
			"no_key":   ApprovalPubKey == "",
		})
	})
	mux.HandleFunc("/api/lock/activate", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code string }
		if !readJSONBody(w, r, &in) {
			return
		}
		d, err := g.deviceID()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if err := verifyApproval(in.Code, d.ID, d.Machine); err != nil {
			writeErr(w, 403, err.Error())
			return
		}
		b, _ := json.Marshal(map[string]string{"code": in.Code})
		if err := os.WriteFile(g.approvalPath(), b, 0o600); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		jsonOut(w, map[string]string{"ok": "اتفعل. أهلا بيك في رفيق"})
	})
}
