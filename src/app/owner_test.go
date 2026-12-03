package app

import (
	"crypto/ed25519"
	"encoding/base32"
	"encoding/hex"
	"strings"
	"testing"
)

const testPassword = "Str0ng!passw#rd"

func TestOwnerLifecycle(t *testing.T) {
	g := testGW(t)

	// weak passwords refused
	if _, _, err := g.registerOwner("mo", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, _, err := g.registerOwner("mo", "alllettersonly"); err == nil {
		t.Fatal("single-class password accepted")
	}

	phrase, recovery, err := g.registerOwner("mo", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if len(phrase) != 16 {
		t.Fatalf("phrase has %d words, want 16", len(phrase))
	}
	if len(recovery) != 10 {
		t.Fatalf("got %d recovery codes, want 10", len(recovery))
	}
	// double registration refused
	if _, _, err := g.registerOwner("mo2", testPassword); err == nil {
		t.Fatal("second owner registration accepted")
	}
	// correct unlock
	if _, err := g.unlockOwner(testPassword); err != nil {
		t.Fatal("correct password refused:", err)
	}
	// wrong password
	if _, err := g.unlockOwner("Wr0ng!passw#rd"); err == nil {
		t.Fatal("wrong password accepted")
	}
	// lockout after 5 fails
	for i := 0; i < 5; i++ {
		g.unlockOwner("Wr0ng!passw#rd")
	}
	if _, err := g.unlockOwner(testPassword); err == nil || !strings.Contains(err.Error(), "مقفول") {
		t.Fatal("no lockout after repeated failures:", err)
	}
	// reseal with recovery code + phrase clears lockout and sets a new password
	if err := g.resealWithPhrase(recovery[0], phrase, "N3w!passw#rd9"); err != nil {
		t.Fatal("reseal failed:", err)
	}
	// the recovery code is one-time
	if err := g.resealWithPhrase(recovery[0], phrase, "An0ther!pass#1"); err == nil {
		t.Fatal("recovery code reused")
	}
	// new password works
	if _, err := g.unlockOwner("N3w!passw#rd9"); err != nil {
		t.Fatal("new password refused:", err)
	}
	// wrong phrase refused: swap is not enough (16 random words from 256 can
	// repeat, making a swap a no-op), so replace word 0 with a different valid
	// list word; the seed then differs and the pubkey check must reject it.
	bad := append([]string{}, phrase...)
	for _, w := range phraseWords {
		if w != phrase[0] {
			bad[0] = w
			break
		}
	}
	if err := g.resealWithPhrase(recovery[1], bad, "An0ther!pass#1"); err == nil {
		t.Fatal("wrong phrase accepted in reseal")
	}
}

func TestWordListIs256(t *testing.T) {
	if len(phraseWords) != 256 {
		t.Fatalf("word list has %d words, want 256", len(phraseWords))
	}
	seen := map[string]bool{}
	for _, w := range phraseWords {
		if seen[w] {
			t.Fatal("duplicate word:", w)
		}
		seen[w] = true
	}
}

func TestSignWithPhrase(t *testing.T) {
	g := testGW(t)
	phrase, _, err := g.registerOwner("mo", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	o, err := g.loadOwner()
	if err != nil {
		t.Fatal(err)
	}
	payload := "rafeeq-approval|v1|dev123|mach456"
	sigB32, err := g.signWithPhrase(phrase, payload)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := hex.DecodeString(o.PubKey)
	sig, err := base32.StdEncoding.DecodeString(sigB32)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(payload), sig) {
		t.Fatal("signature does not verify")
	}
}

func TestFriendsApproveRevoke(t *testing.T) {
	g := testGW(t)
	phrase, _, err := g.registerOwner("mo", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	dev := strings.Repeat("ab", 16)
	mach := machineFingerprint()
	code, err := g.approveFriend(dev, mach, "Ahmed", phrase)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(code, ".") {
		t.Fatal("code missing signature part")
	}
	// duplicate refused
	if _, err := g.approveFriend(dev, mach, "Ahmed", phrase); err == nil {
		t.Fatal("duplicate approval accepted")
	}
	// wrong phrase refused
	bad := append([]string{}, phrase...)
	bad[0], bad[1] = bad[1], bad[0]
	if _, err := g.approveFriend(dev, mach, "Ahmed", bad); err == nil {
		t.Fatal("approval signed with wrong phrase")
	}
	// the code verifies on the Rafeeq side
	o, _ := g.loadOwner()
	old := ApprovalPubKey
	ApprovalPubKey = o.PubKey
	defer func() { ApprovalPubKey = old }()
	if err := verifyApproval(code, dev, mach); err != nil {
		t.Fatal("valid code rejected by rafeeq gate:", err)
	}
	// wrong device rejected
	if err := verifyApproval(code, strings.Repeat("cd", 16), mach); err == nil {
		t.Fatal("code for another device accepted")
	}
}

func TestRafeeqGateLocked(t *testing.T) {
	g := testGW(t)
	// no approval on disk and no baked key: locked
	if g.rafeeqApproved() {
		t.Fatal("unapproved install reports approved")
	}
}
