package app

// Item 17 (coverage map): warn, only warn, when a provider caps the number of accounts.
// No provider's cap is invented here: the owner records a cap he read in the provider's own
// terms (data/account_limits.json). Adding an account above the cap still works and shows a warning.
// A provider answer that talks about an account cap is also turned into the same warning.

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

func (g *Gateway) accountLimitsFile() string { return filepath.Join(g.P.Data(), "account_limits.json") }

func (g *Gateway) accountLimits() map[string]int {
	m := map[string]int{}
	_ = readJSON(g.accountLimitsFile(), &m)
	return m
}

// accountCapWarning returns "" when there is nothing to warn about. count includes the account just added.
func (g *Gateway) accountCapWarning(p Provider, count int) string {
	max := g.accountLimits()[p.ID]
	if max > 0 && count > max {
		return "تحذير: المزود " + p.Name + " مسجّل عنده حد أقصى " + strconv.Itoa(max) + " حساب، وعندك دلوقتي " + strconv.Itoa(count) + ". الحساب اتحفظ، بس ممكن المزود يوقف الزيادة. راجع شروطه."
	}
	return ""
}

// looksLikeAccountCap: a provider message that mentions a cap on accounts (not on requests).
func looksLikeAccountCap(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"too many accounts", "maximum number of accounts", "account limit", "max accounts", "accounts per"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func (g *Gateway) registerAccountLimits(mux *http.ServeMux) {
	g.regAPI(mux, "/api/provider/account-limit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if !g.ownerActionOK(r) {
				writeErr(w, 403, "التأكيد لازم ييجي من واجهة البرنامج نفسها")
				return
			}
			var in struct {
				Provider string `json:"provider"`
				Max      int    `json:"max"`
			}
			if !readJSONBody(w, r, &in) {
				return
			}
			if _, ok := g.provByID(in.Provider); !ok || in.Max < 0 || in.Max > 1000 {
				writeErr(w, 400, "مزود أو رقم غلط")
				return
			}
			g.mu.Lock()
			m := g.accountLimits()
			if in.Max == 0 {
				delete(m, in.Provider)
			} else {
				m[in.Provider] = in.Max
			}
			err := writeJSON(g.accountLimitsFile(), m)
			g.mu.Unlock()
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			g.logDecision("account", "حد حسابات المزود "+in.Provider, strconv.Itoa(in.Max))
		}
		jsonOut(w, map[string]any{"ok": true, "limits": g.accountLimits(), "note": "التحذير بس، مفيش حاجة بتتمنع. الرقم بتسجله انت من شروط المزود، والصفر بيمسحه."})
	})
}
