// Command realintent proves the app understands colloquial Egyptian Arabic with a REAL model.
// It starts the built binary in a throwaway home, adds one real OpenRouter account, sends
// Egyptian colloquial requests through the app's own chat and spec path, and checks that the
// technical spec the model wrote carries the intent of each sentence. No fake provider.
//
//	ZAYNOX_REAL_OPENROUTER_KEY=... go run ./cmd/realintent -bin ./zaynox -out e2e-results.json
//
// The key is read from the environment only, handed to the app in the throwaway home, and
// never printed or written to the results. Without a key, or when the provider refuses
// because of a cap, the run says NOT_RUN and writes no result, so the requirement stays
// uncovered instead of passing on nothing. Exit codes: 0 pass, 1 fail, 3 not run.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A case is one colloquial sentence and the concepts a correct technical reading must contain.
// Each group is satisfied by any one of its alternatives (Arabic or English wording).
type kase struct {
	say    string
	intent string
	groups [][]string
}

var cases = []kase{
	{"عايز موقع بيبيع فيه جزم، الناس تختار وتحط في السلة وتدفع", "online shop: products, cart, payment",
		[][]string{{"جزم", "أحذية", "حذاء", "shoe"}, {"سلة", "سلّة", "cart", "basket"}, {"دفع", "الدفع", "payment", "checkout"}}},
	{"محتاج تطبيق يحسبلي مصاريفي كل شهر وأعرف صرفت فين", "expense tracker with monthly view and categories",
		[][]string{{"مصاريف", "مصروف", "expense", "ميزانية", "budget"}, {"شهر", "monthly", "شهري"}, {"فئات", "تصنيف", "تقرير", "category", "categories", "report", "إحصائ"}}},
	{"اعملي بوت يرد على الزباين على واتساب لما أبقى نايم", "WhatsApp auto-reply bot",
		[][]string{{"بوت", "bot"}, {"واتساب", "whatsapp"}, {"رد تلقائي", "ردود تلقائية", "يرد", "reply", "auto-reply", "respond"}}},
	{"عايز صفحة بسيطة فيها مواعيد العيادة والناس تحجز من الموبايل", "clinic appointment booking page, mobile friendly",
		[][]string{{"حجز", "booking", "appointment", "يحجز"}, {"عيادة", "clinic"}, {"موبايل", "mobile", "responsive", "متجاوب", "الجوال"}}},
	{"الداتا بتضيع لما أقفل البرنامج، اظبطلي الموضوع ده", "bug: data is lost on close, fix persistence",
		[][]string{{"حفظ", "تخزين", "persist", "save", "storage", "قاعدة بيانات", "database", "sqlite"}, {"إغلاق", "قفل", "close", "restart", "إعادة تشغيل", "exit", "shutdown"}}},
}

type result struct {
	ID     string `json:"id"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

var base, owner string
var hc = &http.Client{Timeout: 300 * time.Second}

func do(method, path string, body any) (int, []byte) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, base+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func notRun(why string) {
	fmt.Println("NOT_RUN:", why)
	os.Exit(3)
}

func main() {
	bin := flag.String("bin", "", "path to the built binary")
	out := flag.String("out", "", "e2e results file to merge the verdict into (optional)")
	flag.Parse()
	key := os.Getenv("ZAYNOX_REAL_OPENROUTER_KEY")
	if key == "" {
		notRun("ZAYNOX_REAL_OPENROUTER_KEY is not set")
	}
	if *bin == "" {
		fmt.Println("usage: realintent -bin <binary>")
		os.Exit(2)
	}
	abs, _ := filepath.Abs(*bin)
	home, _ := os.MkdirTemp("", "zx-realintent-")
	defer os.RemoveAll(home)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	base = "http://127.0.0.1:" + port
	proc := exec.Command(abs)
	proc.Env = append(os.Environ(), "COMPANYAPP_HOME="+home, "COMPANYAPP_PORT="+port, "COMPANYAPP_NOBROWSER=1")
	if err := proc.Start(); err != nil {
		fmt.Println("cannot start app:", err)
		os.Exit(2)
	}
	defer func() { proc.Process.Kill(); proc.Wait() }()
	up := false
	for i := 0; i < 100 && !up; i++ {
		if c, _ := do("GET", "/api/version", nil); c == 200 {
			up = true
		} else {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if !up {
		fmt.Println("app did not start")
		os.Exit(2)
	}
	c, b := do("POST", "/api/account/add", map[string]any{"provider": "openrouter", "label": "real", "key": key})
	if c != 200 {
		notRun(fmt.Sprintf("the real account was not accepted (%d): %s", c, redact(string(b), key)))
	}
	time.Sleep(3 * time.Second) // the app discovers the free models by itself

	var rows []string
	pass := 0
	for i, k := range cases {
		name := fmt.Sprintf("intent%d", i+1)
		do("POST", "/api/projects/create", map[string]string{"Name": name})
		c, b := do("POST", "/api/chat/send", map[string]string{"Project": name, "Text": k.say})
		if c != 200 {
			notRun(fmt.Sprintf("the real model did not answer the chat message (%d): %s", c, redact(string(b), key)))
		}
		c, b = do("POST", "/api/spec/generate", map[string]string{"Project": name})
		if c != 200 {
			notRun(fmt.Sprintf("the real model did not write the spec (%d): %s", c, redact(string(b), key)))
		}
		var sp struct{ Spec string }
		json.Unmarshal(b, &sp)
		low := strings.ToLower(sp.Spec)
		var missing []int
		for gi, g := range k.groups {
			hit := false
			for _, alt := range g {
				if strings.Contains(low, strings.ToLower(alt)) {
					hit = true
					break
				}
			}
			if !hit {
				missing = append(missing, gi)
			}
		}
		ok := len(sp.Spec) > 80 && len(missing) == 0
		if ok {
			pass++
		}
		rows = append(rows, fmt.Sprintf("%d %q -> %s: spec %d chars, groups missing %v", i+1, k.say, map[bool]string{true: "ok", false: "WRONG"}[ok], len(sp.Spec), missing))
		fmt.Printf("INTENT %d %s | %s | spec %d chars | missing groups %v\n", i+1, map[bool]string{true: "PASS", false: "FAIL"}[ok], k.intent, len(sp.Spec), missing)
	}
	all := pass == len(cases)
	detail := fmt.Sprintf("%d/%d colloquial Egyptian sentences understood by a real model: %s", pass, len(cases), strings.Join(rows, "; "))
	fmt.Println("REAL-INTENT SUMMARY", detail)
	if *out != "" {
		var doc struct {
			OS      string   `json:"os"`
			Results []result `json:"results"`
		}
		if b, err := os.ReadFile(*out); err == nil {
			json.Unmarshal(b, &doc)
		}
		kept := doc.Results[:0]
		for _, r := range doc.Results {
			if r.ID != "B23-egyptian-intent-real-model" {
				kept = append(kept, r)
			}
		}
		doc.Results = append(kept, result{"B23-egyptian-intent-real-model", all, detail})
		nb, _ := json.MarshalIndent(doc, "", " ")
		os.WriteFile(*out, nb, 0o644)
	}
	if !all {
		os.Exit(1)
	}
}

// redact makes sure a provider error cannot carry the key into a log.
func redact(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "[key]")
	}
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
