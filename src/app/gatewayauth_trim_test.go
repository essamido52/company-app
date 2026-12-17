package app

import (
	"strings"
	"testing"
)

// Regression for the intermittent "key not stored" failure: the encrypted blob
// is binary, and one of its bytes can legitimately be a space, tab or newline.
// Trimming the ciphertext before decrypting drops that byte and the whole
// decrypt fails, so the gateway then reports no key at all. This test walks
// enough nonces to actually hit that case and proves the round trip survives it.
func TestGatewayKeyCiphertextIsNeverTrimmed(t *testing.T) {
	g := testGW(t)
	k, err := loadMasterKey(g.P)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "super-secret-key"
	edge := 0
	for i := 0; i < 400; i++ {
		enc, err := encrypt(k, []byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		if len(enc) > 0 {
			first, last := enc[0], enc[len(enc)-1]
			if strings.ContainsRune(" \t\n\r\v\f", rune(first)) || strings.ContainsRune(" \t\n\r\v\f", rune(last)) {
				edge++
			}
		}
		g.mu.Lock()
		g.settings.GatewayKeyEnc = string(enc)
		g.mu.Unlock()
		// The old code trimmed this blob. Prove that trimming is what broke it.
		if len(enc) > 0 && strings.ContainsRune(" \t\n\r\v\f", rune(enc[len(enc)-1])) {
			if _, derr := decrypt(k, []byte(strings.TrimSpace(string(enc)))); derr == nil {
				t.Fatalf("trimming a whitespace-ended ciphertext decrypted anyway; the guard needs a rethink")
			}
		}
		if got := g.gatewayKey(); got != secret {
			t.Fatalf("iteration %d: gatewayKey returned %q, ciphertext len %d", i, got, len(enc))
		}
	}
	if edge == 0 {
		t.Skip("ENV-SKIP: no whitespace-edged ciphertext in 400 tries; the guard is still in place but unproven this run")
	}
	t.Logf("hit %d ciphertexts whose first or last byte was whitespace", edge)
}
