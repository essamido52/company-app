package app

// The host guard: localhost only by default, and the private LAN ranges only when
// the owner turns it on. Public addresses are refused either way, because Rafeeq
// running on a home machine must never be reachable from the internet by a typo.

import (
	"os"
	"testing"
)

func TestHostGuardLocalhostOnlyByDefault(t *testing.T) {
	os.Unsetenv("COMPANYAPP_ALLOW_LAN")
	for _, h := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		if !isAllowedHost(h) {
			t.Fatalf("%s must be allowed", h)
		}
	}
	for _, h := range []string{"192.168.1.5:8787", "10.0.0.7:8787", "example.com:80", "8.8.8.8:80"} {
		if isAllowedHost(h) {
			t.Fatalf("%s must be refused while the LAN opt-in is off", h)
		}
	}
}

func TestHostGuardLANGetsPrivateRangesOnly(t *testing.T) {
	t.Setenv("COMPANYAPP_ALLOW_LAN", "1")
	for _, h := range []string{"127.0.0.1:8787", "192.168.1.5:8787", "10.0.0.7:8787", "172.16.4.9:8787", "[fe80::1]:8787"} {
		if !isAllowedHost(h) {
			t.Fatalf("%s must be allowed with the LAN opt-in on", h)
		}
	}
	for _, h := range []string{"example.com:80", "8.8.8.8:80", "1.1.1.1:443"} {
		if isAllowedHost(h) {
			t.Fatalf("%s is public and must stay refused even with the LAN opt-in on", h)
		}
	}
}
