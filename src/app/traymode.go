package app

// C9: state helpers for running in the background (tray mode). No UI is touched:
// this only records the mode, when it started, and what the window should do.

import (
	"net/http"
	"sync"
	"time"
)

type scTrayState struct {
	Enabled   bool      `json:"enabled"`
	Since     time.Time `json:"since,omitempty"`
	Note      string    `json:"note,omitempty"`
	Supported bool      `json:"supported"`
}

var scTray = struct {
	mu sync.Mutex
	st scTrayState
}{st: scTrayState{Supported: traySupported}}

func scTrayFile(g *Gateway) string { return scDataFile(g, "tray.json") }

// scTrayLoad reads the saved tray mode once.
func scTrayLoad(g *Gateway) scTrayState {
	scTray.mu.Lock()
	defer scTray.mu.Unlock()
	var st scTrayState
	if err := readJSON(scTrayFile(g), &st); err == nil {
		st.Supported = traySupported
		scTray.st = st
	}
	return scTray.st
}

// scTraySet turns the background mode on or off and records the time.
func scTraySet(g *Gateway, on bool, now time.Time) (scTrayState, error) {
	scTray.mu.Lock()
	st := scTray.st
	st.Enabled = on
	st.Supported = traySupported
	if on {
		if st.Since.IsZero() || !scTray.st.Enabled {
			st.Since = now
		}
		st.Note = "البرنامج شغال في الخلفية، وتقدر توصله من أيقونة التراى."
	} else {
		st.Since = time.Time{}
		st.Note = "الوضع العادي: النافذة بتظهر زي ما هي."
	}
	scTray.st = st
	scTray.mu.Unlock()
	return st, writeJSON(scTrayFile(g), st)
}

// scTrayDescribe is the short state line the UI shows.
func scTrayDescribe(st scTrayState, now time.Time) string {
	if !st.Supported {
		return "التراى مش متاح على النظام ده."
	}
	if !st.Enabled {
		return "مش شغال في الخلفية."
	}
	return "شغال في الخلفية من " + scHumanAgo(now.Sub(st.Since))
}

// scHumanAgo is a short Arabic duration: دقيقة، 5 دقايق، ساعتين.
func scHumanAgo(d time.Duration) string {
	if d < time.Minute {
		return "أقل من دقيقة"
	}
	m := int(d.Minutes())
	switch {
	case m == 1:
		return "دقيقة"
	case m == 2:
		return "دقيقتين"
	case m < 60:
		if m <= 10 {
			return scItoa(m) + " دقايق"
		}
		return scItoa(m) + " دقيقة"
	}
	h := m / 60
	switch h {
	case 1:
		return "ساعة"
	case 2:
		return "ساعتين"
	default:
		return scItoa(h) + " ساعة"
	}
}

// scItoa writes a small number as digits.
func scItoa(n int) string {
	if n < 0 {
		n = -n
	}
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func (g *Gateway) handleTray(w http.ResponseWriter, r *http.Request) {
	st := scTrayLoad(g)
	if r.Method == "POST" {
		var in struct {
			Enabled bool `json:"enabled"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		var err error
		hint := ""
		if in.Enabled {
			// the icon must really appear before the mode is saved as on
			if terr := trayStart(func() { openDesktop("http://" + listenAddr) }, func() { openDesktop("http://" + listenAddr + "/?quick=1") }); terr != nil {
				if terr.Error() != "" {
					writeErr(w, 400, terr.Error())
					return
				}
				hint = "الأيقونة ظهرت، بس الاختصار Ctrl+Alt+Z محجوز لبرنامج تاني."
			} else {
				hint = "الأيقونة ظهرت. الاختصار العام: Ctrl+Alt+Z (فتح)، Ctrl+Alt+Q (سؤال سريع)."
			}
		} else {
			trayStop()
		}
		st, err = scTraySet(g, in.Enabled, g.now())
		st.Note += " " + hint
		if err != nil {
			writeErr(w, 400, "مقدرتش أحفظ وضع الخلفية")
			return
		}
	}
	jsonOut(w, map[string]any{
		"enabled":   st.Enabled,
		"since":     st.Since.Format(time.RFC3339),
		"note":      st.Note,
		"state":     scTrayDescribe(st, g.now()),
		"supported": traySupported,
	})
}
