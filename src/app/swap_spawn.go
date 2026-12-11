package app

import (
	"errors"
	"strconv"
)

// Starting the swap helper is the step that can fail without a trace: Windows refuses the
// call outright when this process sits in a job object that does not allow breakaway (a
// CI runner is one), and a refused start looks exactly like "nothing happened" — no
// helper, no lock, no log line. So the flags are tried in a chain, and every refusal is
// written down with its literal error and its flags.
const (
	swapFlagDetachedProcess  = 0x00000008 // DETACHED_PROCESS: no console of its own
	swapFlagNewProcessGroup  = 0x00000200 // CREATE_NEW_PROCESS_GROUP
	swapFlagBreakawayFromJob = 0x01000000 // CREATE_BREAKAWAY_FROM_JOB
	// 163: CREATE_NO_WINDOW gives the helper a console that exists but is never shown.
	// DETACHED_PROCESS gives it no console at all, so every console tool the script runs
	// (ping, powershell, taskkill) allocates its own window in front of the owner.
	swapFlagNoWindow = 0x08000000
)

type swapStartAttempt struct {
	flags uint32
	name  string
}

// swapStartAttempts is the order the helper is started in: the plain form first, because a
// job object that forbids breakaway refuses the call outright and writes an error line on
// every single start on those machines. Breakaway is still tried second, for the machines
// that allow it, and the plain form once more because a transient refusal (an antivirus
// holding the image for a moment) usually clears on the next call.
func swapStartAttempts() []swapStartAttempt {
	base := uint32(swapFlagDetachedProcess | swapFlagNewProcessGroup)
	return []swapStartAttempt{
		{base, "detached+new group"},
		{base | swapFlagBreakawayFromJob, "detached+new group+breakaway"},
		{base, "detached+new group, second try"},
	}
}

// swapSpawnLog is where a refused start is recorded. main points it at update.log, which
// is the file the owner is told to look at.
var swapSpawnLog = func(string) {}

// swapSpawnChain tries each flag set until one starts the helper. A success stops the
// chain; a refusal is logged with the flags it used and the literal error. When every
// attempt is refused the error says so in one sentence, and the caller shows it as it is.
func swapSpawnChain(start func(flags uint32) error, logf func(string)) error {
	var last error
	for _, a := range swapStartAttempts() {
		err := start(a.flags)
		if err == nil {
			return nil
		}
		last = err
		if logf != nil {
			logf("swap helper start failed (" + a.name + ", flags 0x" +
				strconv.FormatUint(uint64(a.flags), 16) + "): " + err.Error())
		}
	}
	if last == nil {
		last = errors.New("unknown error")
	}
	return errors.New("مش قادر أشغّل مساعد التبديل: " + last.Error())
}
