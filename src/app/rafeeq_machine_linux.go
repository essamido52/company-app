//go:build linux

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// machineFingerprint binds a Rafeeq approval to one machine: /etc/machine-id.
func machineFingerprint() string {
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return "unknown"
	}
	h := sha256.Sum256([]byte("rafeeq-machine:" + strings.TrimSpace(string(b))))
	return hex.EncodeToString(h[:])
}
