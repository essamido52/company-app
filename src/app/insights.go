package app

// Insights: turns the real request logs (gateway-*.jsonl) into three honest
// signals Mo asked for: repeated errors that deserve a proposed rule, providers
// whose failure rate is getting worse, and per-model real-run success stats.
// Read-only: it proposes, it never changes rules or routing by itself.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type insightRuleProposal struct {
	Provider string `json:"provider"`
	Reason   string `json:"reason"`
	Count    int    `json:"count"`
	Proposal string `json:"proposal"`
}

type insightDegradation struct {
	Provider   string  `json:"provider"`
	RecentFail float64 `json:"recent_fail_rate"`
	BeforeFail float64 `json:"before_fail_rate"`
	Recent     int     `json:"recent_requests"`
	Note       string  `json:"note"`
}

type insightModel struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	OK       int    `json:"ok"`
	Fail     int    `json:"fail"`
}

type insightsOut struct {
	RuleProposals []insightRuleProposal `json:"rule_proposals"`
	Degradation   []insightDegradation  `json:"degradation"`
	Models        []insightModel        `json:"models"`
	Requests      int                   `json:"requests"`
	Days          int                   `json:"days"`
}

// readRecentLogs parses the last days of gateway request logs (best effort).
func (g *Gateway) readRecentLogs(days int) []logEntry {
	dir := g.P.Logs()
	var out []logEntry
	for d := 0; d < days; d++ {
		day := g.now().AddDate(0, 0, -d).Format("2006-01-02")
		b, err := os.ReadFile(filepath.Join(dir, "gateway-"+day+".jsonl"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var e logEntry
			if json.Unmarshal([]byte(line), &e) == nil {
				out = append(out, e)
			}
		}
	}
	return out
}

var reasonArabic = map[string]string{
	"network":      "مشكلة اتصال",
	"rate_limit":   "وصول لحد الاستخدام",
	"auth":         "مفتاح مرفوض",
	"paid":         "موديل مدفوع",
	"client_error": "الطلب نفسه مرفوض",
	"server_error": "خطأ من سيرفر المزود",
	"empty_reply":  "رد فاضي",
	"overloaded":   "الموديل مضغوط",
}

func (g *Gateway) computeInsights() insightsOut {
	entries := g.readRecentLogs(3)
	out := insightsOut{Requests: len(entries), Days: 3}
	type rk struct{ prov, reason string }
	reasonCount := map[rk]int{}
	type mk struct{ prov, model string }
	modelOK, modelFail := map[mk]int{}, map[mk]int{}
	type pk struct{ prov string }
	recentAll, recentFail := map[string]int{}, map[string]int{}
	beforeAll, beforeFail := map[string]int{}, map[string]int{}
	sixHoursAgo := g.now().Add(-6 * time.Hour)
	dayAgo := g.now().Add(-24 * time.Hour)

	for _, e := range entries {
		ts, err := time.Parse(time.RFC3339, e.Time)
		if err != nil {
			continue
		}
		failedReq := e.Result != "ok"
		for _, a := range e.Attempts {
			k := mk{a.Provider, a.Model}
			if a.Status == 200 {
				modelOK[k]++
			} else {
				modelFail[k]++
				if ts.After(dayAgo) && a.Reason != "" {
					reasonCount[rk{a.Provider, a.Reason}]++
				}
			}
		}
		for _, a := range e.Attempts {
			if ts.After(sixHoursAgo) {
				recentAll[a.Provider]++
				if a.Status != 200 {
					recentFail[a.Provider]++
				}
			} else if ts.After(dayAgo) {
				beforeAll[a.Provider]++
				if a.Status != 200 {
					beforeFail[a.Provider]++
				}
			}
		}
		_ = failedReq
	}

	for k, n := range reasonCount {
		if n < 3 {
			continue
		}
		ar := k.reason
		if v, ok := reasonArabic[k.reason]; ok {
			ar = v
		}
		out.RuleProposals = append(out.RuleProposals, insightRuleProposal{
			Provider: k.prov, Reason: k.reason, Count: n,
			Proposal: "مزود " + k.prov + " فشل " + strconv.Itoa(n) + " مرات بنفس السبب (" + ar + ") في آخر ٢٤ ساعة. اقتراح قاعدة: لو السبب ده اتكرر من نفس المزود، سيبه فترة أطول أو قلل الاعتماد عليه للمهام المهمة.",
		})
	}
	sort.Slice(out.RuleProposals, func(i, j int) bool { return out.RuleProposals[i].Count > out.RuleProposals[j].Count })

	for prov, n := range recentAll {
		if n < 5 {
			continue
		}
		rf := float64(recentFail[prov]) / float64(n)
		bf := 0.0
		if beforeAll[prov] > 0 {
			bf = float64(beforeFail[prov]) / float64(beforeAll[prov])
		}
		if rf >= 0.5 && rf > bf+0.3 {
			out.Degradation = append(out.Degradation, insightDegradation{
				Provider: prov, RecentFail: rf, BeforeFail: bf, Recent: n,
				Note: "مزود " + prov + " بيفشل كتير في آخر ٦ ساعات (" + pct(rf) + ") مقارنة بقبل كده (" + pct(bf) + "). غالباً مشكلة عندهم مش عندك.",
			})
		}
	}

	for k, ok := range modelOK {
		out.Models = append(out.Models, insightModel{Provider: k.prov, Model: k.model, OK: ok, Fail: modelFail[k]})
	}
	for k, f := range modelFail {
		if modelOK[k] == 0 {
			out.Models = append(out.Models, insightModel{Provider: k.prov, Model: k.model, OK: 0, Fail: f})
		}
	}
	sort.Slice(out.Models, func(i, j int) bool { return out.Models[i].OK+out.Models[i].Fail > out.Models[j].OK+out.Models[j].Fail })
	if len(out.Models) > 50 {
		out.Models = out.Models[:50]
	}
	return out
}

func pct(f float64) string {
	return strconv.Itoa(int(f*100+0.5)) + "%"
}

func (g *Gateway) handleInsights(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, g.computeInsights())
}
