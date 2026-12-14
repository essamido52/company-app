package app

// Gateway API key for clients (Mo 10:17 AM): the local app talks to the gateway
// over loopback and stays open, but anything arriving from another machine needs
// the key the owner sets. Without a key set, non-local requests are refused
// rather than silently served.

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

func (g *Gateway) gatewayKey() string {
	g.mu.Lock()
	enc := g.settings.GatewayKeyEnc
	g.mu.Unlock()
	if enc == "" {
		return ""
	}
	k, err := loadMasterKey(g.P)
	if err != nil {
		return ""
	}
	b, err := decrypt(k, []byte(enc))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// clientAuth guards the OpenAI-compatible surface (/v1/...). Loopback stays open
// for the app itself; other clients need the key.
func (g *Gateway) clientAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		if requestIsLocal(r) {
			next.ServeHTTP(w, r)
			return
		}
		key := g.gatewayKey()
		if key == "" {
			writeErr(w, 401, "الوصول من جهاز تاني محتاج مفتاح للبوابة. حدده من الإعدادات (مفتاح بوابة العملاء).")
			return
		}
		got := strings.TrimSpace(r.Header.Get("Authorization"))
		got = strings.TrimSpace(strings.TrimPrefix(got, "Bearer"))
		got = strings.TrimSpace(got)
		if subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			writeErr(w, 401, "مفتاح البوابة غلط")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requestIsLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g *Gateway) registerGatewayAuth(mux *http.ServeMux) {
	// z245: حالة مفتاح التشفير. الشاشة بتقراها عشان تقول للمستخدم إن المفاتيح
	// مربوطة بالجهاز بدل ما يلاقي مفاتيحه مش شغالة من غير سبب.
	g.regAPI(mux, "/api/masterkey/status", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(g.P.MasterKey())
		protected := err == nil && strings.HasPrefix(string(b), "dpapi1:")
		jsonOut(w, map[string]any{
			"protected": protected,
			"dpapi":     dpapiAvailable(),
			"exists":    err == nil,
			"path":      g.P.MasterKey(),
			"reason":    MasterKeyResetReason,
		})
	})
	g.regAPI(mux, "/api/gateway/status", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"has_key": g.gatewayKey() != "", "local_open": true})
	})
	g.regAPI(mux, "/api/gateway/key", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key   string `json:"key"`
			Clear bool   `json:"clear"`
		}
		if !readJSONBody(w, r, &in) {
			return
		}
		g.mu.Lock()
		if in.Clear {
			g.settings.GatewayKeyEnc = ""
		} else if k := strings.TrimSpace(in.Key); k != "" {
			if len(k) < 8 {
				g.mu.Unlock()
				writeErr(w, 400, "المفتاح قصير: 8 حروف على الأقل")
				return
			}
			mk, err := loadMasterKey(g.P)
			if err != nil {
				g.mu.Unlock()
				writeErr(w, 500, "مفتاح التشفير مش متاح")
				return
			}
			enc, err := encrypt(mk, []byte(k))
			if err != nil {
				g.mu.Unlock()
				writeErr(w, 500, "التشفير فشل")
				return
			}
			g.settings.GatewayKeyEnc = string(enc)
		}
		s := g.settings
		_ = writeJSON(g.P.Settings(), s)
		g.mu.Unlock()
		g.logDecision("gateway", "مفتاح بوابة العملاء", "has_key="+boolWord(s.GatewayKeyEnc != ""))
		jsonOut(w, map[string]any{"ok": true, "has_key": s.GatewayKeyEnc != ""})
	})
}

func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// secure is the outer gate: the local UI keeps its loopback + origin rules, and
// remote machines may reach only the OpenAI-compatible surface, where clientAuth
// has already checked the gateway key.
func (g *Gateway) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Every route, /v1 included: a foreign Host is a DNS-rebinding attempt and
		// a foreign Origin is another page in the browser talking to us.
		if !isAllowedHost(r.Host) {
			http.Error(w, "forbidden", 403)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			// The whole origin, port included: http://localhost:3000 is another
			// program on this machine, not our own page.
			if !sameOrigin(o, r.Host) {
				http.Error(w, "forbidden origin", 403)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin reports whether an Origin header names this very server: same scheme
// family (http on loopback), same host and the same port.
func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if !isAllowedHost(u.Host) || !isAllowedHost(host) {
		return false
	}
	oh, op := splitHostPortLoose(u.Host)
	sh, sp := splitHostPortLoose(host)
	if oh != sh {
		return false
	}
	if op == "" {
		op = "80"
	}
	if sp == "" {
		sp = "80"
	}
	return op == sp
}

// splitHostPortLoose splits a host into host and port, leaving the port empty
// when the address carries none.
func splitHostPortLoose(h string) (string, string) {
	if host, port, err := net.SplitHostPort(h); err == nil {
		return strings.Trim(host, "[]"), port
	}
	return strings.Trim(h, "[]"), ""
}

// ownerActionOK is the gate in front of the actions that start a program on this
// machine. The app's own page carries a per-process token in a SameSite cookie and
// echoes it in a header; a request without it did not come from the app's window.
func (g *Gateway) ownerActionOK(r *http.Request) bool {
	if g.ownerToken == "" {
		return false
	}
	if r.Header.Get("X-Owner-Token") != g.ownerToken {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r.Host) {
		return false
	}
	return true
}

// ownerTokenCookie hands the token to the app's own page. SameSite=Strict keeps
// another site from riding along, and the page echoes it back in a header.
func (g *Gateway) ownerTokenCookie(w http.ResponseWriter) {
	if g.ownerToken == "" {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "zx_owner", Value: g.ownerToken, Path: "/", SameSite: http.SameSiteStrictMode})
}
