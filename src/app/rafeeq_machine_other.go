//go:build !windows && !linux

package app

func machineFingerprint() string { return "unknown" }
