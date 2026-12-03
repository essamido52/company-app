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
	b, err := decrypt(k, []byte(strings.TrimSpace(enc)))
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
		remote := strings.HasPrefix(r.URL.Path, "/v1/")
		if !isLocalHost(r.Host) && !remote {
			http.Error(w, "forbidden", 403)
			return
		}
		if !remote {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || !isLocalHost(u.Host) {
					http.Error(w, "forbidden origin", 403)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
