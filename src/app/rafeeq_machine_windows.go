//go:build windows

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"strings"
)

// machineFingerprint binds a Rafeeq approval to one PC: Windows MachineGuid.
func machineFingerprint() string {
	out, err := exec.Command("reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid").Output()
	if err != nil {
		return "unknown"
	}
	parts := strings.Fields(string(out))
	guid := parts[len(parts)-1]
	h := sha256.Sum256([]byte("rafeeq-machine:" + guid))
	return hex.EncodeToString(h[:])
}
