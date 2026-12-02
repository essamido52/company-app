package app

// Built-in toolkit: real security and networking tools written in pure Go and
// compiled into the exe, so they work offline on Windows and Linux with zero
// setup and no third-party licenses to worry about. Framing is defensive and
// educational: the port scanner and header checks are for his own machines,
// lab and CTF work (Mo is a SOC analyst student), and the UI says so.

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type toolResult struct {
	Tool   string `json:"tool"`
	Output string `json:"output"`
	Err    string `json:"error,omitempty"`
}

// runTool dispatches a toolkit call. Every tool is a pure function over its
// inputs except the ones marked online (dns, headers, whois) which use the
// network with hard timeouts and say so in their output.
func runTool(tool, input, extra string) toolResult {
	r := toolResult{Tool: tool}
	var out string
	var err error
	switch tool {
	case "subnet":
		out, err = subnetCalc(input)
	case "hashid":
		out, err = hashIdentify(input)
	case "decode":
		out, err = decodeAny(input)
	case "ioc":
		out, err = extractIOCs(input)
	case "password":
		out, err = passwordCheck(input)
	case "regex":
		out, err = regexTry(input, extra)
	case "ports":
		out, err = portCheck(input, extra)
	case "dns":
		out, err = dnsReport(input)
	case "headers":
		out, err = headerReport(input)
	case "logparse":
		out, err = logSummarize(input)
	case "unixtime":
		out, err = unixTime(input)
	default:
		err = fmt.Errorf("أداة غير معروفة: %s", tool)
	}
	if err != nil {
		r.Err = err.Error()
	} else {
		r.Output = out
	}
	return r
}

// toolList powers the UI dropdown; kept as data so adding a tool is additive.
var toolList = []struct {
	ID, Name, Placeholder, ExtraLabel string
	Online                            bool
}{
	{"subnet", "حاسبة الشبكات (CIDR)", "192.168.1.0/24", "", false},
	{"ports", "فحص بورتات (جهازك أو معملك)", "127.0.0.1", "بورتات (اختياري، مثال: 22,80,443)", false},
	{"hashid", "تعيين نوع الهاش", "5f4dcc3b5aa765d61d8327deb882cf99", "", false},
	{"decode", "فك ترميز (base64/hex/url/JWT)", "aGVsbG8gd29ybGQ=", "", false},
	{"ioc", "استخراج IOCs من نص", "الصق لوج أو نص فيه IPs ودومينات وهاشات", "", false},
	{"dns", "استعلام DNS (online)", "example.com", "", true},
	{"headers", "فحص security headers لموقع (online)", "https://example.com", "", false},
	{"logparse", "تلخيص لوج", "الصق أسطر لوج", "", false},
	{"regex", "تجربة regex", "النص هنا", "الـpattern", false},
	{"password", "قياس قوة باسورد (offline، مش بيتبعت لأي حد)", "جرب باسورد", "", false},
	{"unixtime", "تحويل unix timestamp", "1733145600", "", false},
}

func subnetCalc(cidr string) (string, error) {
	cidr = strings.TrimSpace(cidr)
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", fmt.Errorf("CIDR مش مفهوم: %v", err)
	}
	ones, bits := ipnet.Mask.Size()
	ip := ipnet.IP.Mask(ipnet.Mask)
	var b strings.Builder
	fmt.Fprintf(&b, "الشبكة: %s/%d\n", ip, ones)
	fmt.Fprintf(&b, "القناع: %s\n", net.IP(ipnet.Mask).String())
	if bits == 32 {
		last := make(net.IP, len(ip))
		copy(last, ip)
		for i := range last {
			last[i] |= ^ipnet.Mask[i]
		}
		hosts := 1 << (bits - ones)
		fmt.Fprintf(&b, "الـbroadcast/آخر عنوان: %s\n", last)
		fmt.Fprintf(&b, "عدد العناوين: %d", hosts)
		if hosts > 2 {
			fmt.Fprintf(&b, " (قابلة للأجهزة: %d، أول جهاز %s وآخر جهاز %s)", hosts-2, nextIP(ip), prevIP(last))
		}
		fmt.Fprintln(&b)
		fmt.Fprintf(&b, "الكلاس التقريبي: %s", ipClass(ip))
		if ip.IsPrivate() {
			b.WriteString("، عنوان خاص (private)")
		}
	} else {
		fmt.Fprintf(&b, "عدد العناوين: 2^%d (IPv6)\n", bits-ones)
	}
	return b.String(), nil
}

func nextIP(ip net.IP) net.IP {
	n := make(net.IP, len(ip))
	copy(n, ip)
	for i := len(n) - 1; i >= 0; i-- {
		n[i]++
		if n[i] != 0 {
			break
		}
	}
	return n
}

func prevIP(ip net.IP) net.IP {
	n := make(net.IP, len(ip))
	copy(n, ip)
	for i := len(n) - 1; i >= 0; i-- {
		n[i]--
		if n[i] != 255 {
			break
		}
	}
	return n
}

func ipClass(ip net.IP) string {
	b := ip.To4()
	if b == nil {
		return "IPv6"
	}
	switch {
	case b[0] < 128:
		return "A"
	case b[0] < 192:
		return "B"
	case b[0] < 224:
		return "C"
	case b[0] < 240:
		return "D (multicast)"
	default:
		return "E"
	}
}

func hashIdentify(h string) (string, error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return "", fmt.Errorf("الصق الهاش الأول")
	}
	isHex := true
	for _, c := range h {
		if !unicode.Is(unicode.Digit, c) && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			isHex = false
			break
		}
	}
	var guesses []string
	if isHex {
		switch len(h) {
		case 32:
			guesses = []string{"MD5 (الأرجح)", "NTLM", "MD4"}
		case 40:
			guesses = []string{"SHA-1 (الأرجح)", "RIPEMD-160"}
		case 56:
			guesses = []string{"SHA-224"}
		case 64:
			guesses = []string{"SHA-256 (الأرجح)", "SHA3-256", "BLAKE2s"}
		case 96:
			guesses = []string{"SHA-384"}
		case 128:
			guesses = []string{"SHA-512 (الأرجح)", "SHA3-512", "BLAKE2b"}
		case 8:
			guesses = []string{"CRC32"}
		case 16:
			guesses = []string{"MySQL323", "CRC64"}
		}
	} else if strings.HasPrefix(h, "$2a$") || strings.HasPrefix(h, "$2b$") || strings.HasPrefix(h, "$2y$") {
		guesses = []string{"bcrypt"}
	} else if strings.HasPrefix(h, "$argon2") {
		guesses = []string{"Argon2"}
	} else if strings.HasPrefix(h, "$6$") {
		guesses = []string{"sha512crypt (Linux /etc/shadow)"}
	} else if strings.HasPrefix(h, "$5$") {
		guesses = []string{"sha256crypt"}
	} else if strings.HasPrefix(h, "$1$") {
		guesses = []string{"md5crypt"}
	} else if strings.HasPrefix(h, "$P$") || strings.HasPrefix(h, "$H$") {
		guesses = []string{"phpass (WordPress)"}
	} else if strings.HasPrefix(h, "{SSHA}") {
		guesses = []string{"Salted SHA-1 (LDAP)"}
	}
	if len(guesses) == 0 {
		return "مش قادر أعين النوع بثقة. الطول " + strconv.Itoa(len(h)) + " والرموز " + map[bool]string{true: "hex", false: "مش hex"}[isHex] + ".\nجرب hashid أو hash-identifier للأنواع النادرة.", nil
	}
	return "الترجيحات: " + strings.Join(guesses, " · ") + "\nملحوظة: تعيين النوع من الطول والشكل ترجيح مش يقين.", nil
}

func decodeAny(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("الصق النص الأول")
	}
	var b strings.Builder
	tried := 0
	if strings.Count(s, ".") == 2 { // looks like a JWT
		parts := strings.Split(s, ".")
		for i, name := range []string{"header", "payload"} {
			if i >= len(parts) {
				break
			}
			if raw, err := base64.RawURLEncoding.DecodeString(parts[i]); err == nil {
				var pretty map[string]any
				if json.Unmarshal(raw, &pretty) == nil {
					pj, _ := json.MarshalIndent(pretty, "", "  ")
					fmt.Fprintf(&b, "JWT %s:\n%s\n", name, pj)
					tried++
				}
			}
		}
		if tried > 0 {
			b.WriteString("ملحوظة: فك الـJWT مش تحقق من توقيعه.\n")
			return b.String(), nil
		}
	}
	if raw, err := base64.StdEncoding.DecodeString(s); err == nil && looksText(raw) {
		fmt.Fprintf(&b, "base64:\n%s\n", raw)
		tried++
	} else if raw, err := base64.RawStdEncoding.DecodeString(s); err == nil && looksText(raw) {
		fmt.Fprintf(&b, "base64 (بدون padding):\n%s\n", raw)
		tried++
	}
	if raw, err := hex.DecodeString(s); err == nil && looksText(raw) {
		fmt.Fprintf(&b, "hex:\n%s\n", raw)
		tried++
	}
	if u, err := url.QueryUnescape(s); err == nil && u != s {
		fmt.Fprintf(&b, "URL encoding:\n%s\n", u)
		tried++
	}
	if tried == 0 {
		return "", fmt.Errorf("مش base64 ولا hex ولا URL ولا JWT واضح")
	}
	return b.String(), nil
}

func looksText(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	printable := 0
	for _, c := range b {
		if c == '\n' || c == '\r' || c == '\t' || (c >= 32 && c < 127) || c >= 0x80 {
			printable++
		}
	}
	return printable*100/len(b) > 85
}

var (
	reIPv4   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reDomain = regexp.MustCompile(`\b(?:[a-zA-Z0-9-]+\.)+[a-zA-Z]{2,}\b`)
	reEmail  = regexp.MustCompile(`\b[\w.+-]+@[\w-]+\.[\w.]+\b`)
	reURL    = regexp.MustCompile(`https?://[^\s<>"']+`)
	reMD5    = regexp.MustCompile(`\b[0-9a-fA-F]{32}\b`)
	reSHA1   = regexp.MustCompile(`\b[0-9a-fA-F]{40}\b`)
	reSHA256 = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)
)

func extractIOCs(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("الصق النص الأول")
	}
	uniq := func(in []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, s := range in {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
		sort.Strings(out)
		return out
	}
	sections := []struct {
		name  string
		items []string
	}{
		{"IPs", uniq(reIPv4.FindAllString(text, 50))},
		{"دومينات", uniq(reDomain.FindAllString(text, 50))},
		{"إيميلات", uniq(reEmail.FindAllString(text, 50))},
		{"روابط", uniq(reURL.FindAllString(text, 50))},
		{"SHA-256", uniq(reSHA256.FindAllString(text, 50))},
		{"SHA-1", uniq(reSHA1.FindAllString(text, 50))},
		{"MD5", uniq(reMD5.FindAllString(text, 50))},
	}
	var b strings.Builder
	found := 0
	for _, s := range sections {
		if len(s.items) == 0 {
			continue
		}
		found += len(s.items)
		fmt.Fprintf(&b, "%s (%d):\n", s.name, len(s.items))
		for _, it := range s.items {
			b.WriteString("  " + it + "\n")
		}
	}
	if found == 0 {
		return "ملقيتش IOCs واضحة في النص ده.", nil
	}
	return b.String(), nil
}

func passwordCheck(pw string) (string, error) {
	if pw == "" {
		return "", fmt.Errorf("اكتب باسورد الأول")
	}
	score := 0
	var issues []string
	if len(pw) >= 12 {
		score += 2
	} else if len(pw) >= 8 {
		score++
	} else {
		issues = append(issues, "أقل من 8 حروف")
	}
	if len(pw) < 12 {
		issues = append(issues, "الأفضل 12 حرف أو أكتر")
	}
	classes := 0
	for _, test := range []struct {
		ok   func(rune) bool
		name string
	}{
		{unicode.IsLower, "حروف صغيرة"}, {unicode.IsUpper, "حروف كبيرة"},
		{unicode.IsDigit, "أرقام"}, {func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }, "رموز"},
	} {
		if strings.IndexFunc(pw, test.ok) >= 0 {
			classes++
		} else {
			issues = append(issues, "مفيهاش "+test.name)
		}
	}
	score += classes
	lower := strings.ToLower(pw)
	for _, bad := range []string{"password", "123456", "qwerty", "admin", "letmein", "باسورد"} {
		if strings.Contains(lower, bad) {
			score = 0
			issues = append(issues, "فيه كلمة شائعة سهلة التخمين")
			break
		}
	}
	levels := []string{"ضعيف جدا", "ضعيف", "مقبول", "كويس", "قوي", "قوي جدا", "ممتاز"}
	if score > 6 {
		score = 6
	}
	out := "التقييم: " + levels[score] + "\n"
	if len(issues) > 0 {
		out += "ملاحظات:\n"
		for _, i := range issues {
			out += "  - " + i + "\n"
		}
	}
	out += "الفحص ده محلي تماما، الباسورد مش بيتبعت لأي حد."
	return out, nil
}

func regexTry(text, pattern string) (string, error) {
	if pattern == "" {
		return "", fmt.Errorf("اكتب الـpattern في خانته")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("pattern مش سليم: %v", err)
	}
	matches := re.FindAllString(text, 20)
	if len(matches) == 0 {
		return "مفيش matches.", nil
	}
	return fmt.Sprintf("%d match:\n%s", len(matches), strings.Join(matches, "\n")), nil
}

// portCheck connects to a small set of TCP ports with hard timeouts. Defensive
// framing: meant for his own machines, lab VMs and CTF boxes.
func portCheck(host, ports string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		host = "127.0.0.1"
	}
	if net.ParseIP(host) == nil {
		if _, err := net.LookupHost(host); err != nil {
			return "", fmt.Errorf("الهدف مش IP ولا اسم مفهوم: %v", err)
		}
	}
	var list []int
	if strings.TrimSpace(ports) == "" {
		list = []int{21, 22, 23, 25, 53, 80, 110, 143, 443, 445, 993, 995, 3306, 3389, 5432, 8080, 8443}
	} else {
		for _, p := range strings.Split(ports, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("بورت مش سليم: %s", p)
			}
			list = append(list, n)
		}
	}
	if len(list) > 100 {
		return "", fmt.Errorf("الحد الأقصى 100 بورت في المرة، عشان الاستخدام يفضل معملي")
	}
	type res struct {
		port int
		open bool
	}
	ch := make(chan res, len(list))
	for _, p := range list {
		go func(p int) {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(p)), 800*time.Millisecond)
			if err == nil {
				c.Close()
				ch <- res{p, true}
			} else {
				ch <- res{p, false}
			}
		}(p)
	}
	var openPorts []int
	for range list {
		r := <-ch
		if r.open {
			openPorts = append(openPorts, r.port)
		}
	}
	sort.Ints(openPorts)
	if len(openPorts) == 0 {
		return "مفيش بورت مفتوح من اللي اتفحصت على " + host + ".", nil
	}
	out := fmt.Sprintf("بورتات مفتوحة على %s: %v\n", host, openPorts)
	names := map[int]string{21: "FTP", 22: "SSH", 23: "Telnet", 25: "SMTP", 53: "DNS", 80: "HTTP", 110: "POP3", 143: "IMAP", 443: "HTTPS", 445: "SMB", 993: "IMAPS", 995: "POP3S", 3306: "MySQL", 3389: "RDP", 5432: "PostgreSQL", 8080: "HTTP-alt", 8443: "HTTPS-alt"}
	for _, p := range openPorts {
		if n, ok := names[p]; ok {
			out += fmt.Sprintf("  %d = %s\n", p, n)
		}
	}
	return out + "الفحص TCP connect بس، مخصص لأجهزتك ومعملك.", nil
}

func dnsReport(name string) (string, error) {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(name, "https://"), "http://"))
	name = strings.Split(name, "/")[0]
	if name == "" {
		return "", fmt.Errorf("اكتب دومين الأول")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := net.DefaultResolver
	var b strings.Builder
	ips, err := r.LookupHost(ctx, name)
	if err != nil {
		return "", fmt.Errorf("DNS lookup فشل: %v", err)
	}
	fmt.Fprintf(&b, "عناوين %s:\n", name)
	for _, ip := range ips {
		b.WriteString("  " + ip + "\n")
	}
	if mx, err := r.LookupMX(ctx, name); err == nil && len(mx) > 0 {
		b.WriteString("MX:\n")
		for _, m := range mx {
			fmt.Fprintf(&b, "  %s (pref %d)\n", m.Host, m.Pref)
		}
	}
	if txt, err := r.LookupTXT(ctx, name); err == nil && len(txt) > 0 {
		b.WriteString("TXT (SPF/DKIM ونحوها):\n")
		for _, t := range txt {
			if len(t) > 120 {
				t = t[:120] + "..."
			}
			b.WriteString("  " + t + "\n")
		}
	}
	b.WriteString("(استعلام حقيقي على النت)")
	return b.String(), nil
}

// headerReport fetches a site's response headers and grades the security ones.
func headerReport(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = "https://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("رابط مش مفهوم")
	}
	cl := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}}
	resp, err := cl.Head(u.String())
	if err != nil {
		resp, err = cl.Get(u.String())
		if err != nil {
			return "", fmt.Errorf("مقدرتش أوصل: %v", err)
		}
	}
	defer resp.Body.Close()
	wanted := []struct {
		h, why string
	}{
		{"Strict-Transport-Security", "بيمنع الرجوع لـHTTP"},
		{"Content-Security-Policy", "بيحدد مصادر السكريبتات والمحتوى"},
		{"X-Content-Type-Options", "بيمنع تخمين نوع الملف (nosniff)"},
		{"X-Frame-Options", "بيحمي من clickjacking"},
		{"Referrer-Policy", "بيتحكم في تسريب الروابط"},
		{"Permissions-Policy", "بيقيد الكاميرا والمايك والمكان"},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s -> %d\n", u.String(), resp.StatusCode)
	missing := 0
	for _, w := range wanted {
		v := resp.Header.Get(w.h)
		if v == "" {
			fmt.Fprintf(&b, "  ناقص: %s (%s)\n", w.h, w.why)
			missing++
		} else {
			if len(v) > 80 {
				v = v[:80] + "..."
			}
			fmt.Fprintf(&b, "  موجود: %s: %s\n", w.h, v)
		}
	}
	if srv := resp.Header.Get("Server"); srv != "" {
		fmt.Fprintf(&b, "Server: %s\n", srv)
	}
	fmt.Fprintf(&b, "النتيجة: %d من %d headers موجودة. (فحص حقيقي على النت، للمواقع اللي تملكها أو معملك)", len(wanted)-missing, len(wanted))
	return b.String(), nil
}

var (
	reLogLevel = regexp.MustCompile(`(?i)\b(ERROR|WARN(?:ING)?|INFO|DEBUG|CRITICAL|FATAL)\b`)
	reLogIP    = reIPv4
)

func logSummarize(text string) (string, error) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("الصق أسطر اللوج الأول")
	}
	levels := map[string]int{}
	ips := map[string]int{}
	for _, ln := range lines {
		if m := reLogLevel.FindStringSubmatch(ln); m != nil {
			lvl := strings.ToUpper(m[1])
			if lvl == "WARNING" {
				lvl = "WARN"
			}
			levels[lvl]++
		}
		for _, ip := range reLogIP.FindAllString(ln, 5) {
			ips[ip]++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "عدد الأسطر: %d\n", len(lines))
	if len(levels) > 0 {
		b.WriteString("المستويات:\n")
		for _, lvl := range []string{"FATAL", "CRITICAL", "ERROR", "WARN", "INFO", "DEBUG"} {
			if n := levels[lvl]; n > 0 {
				fmt.Fprintf(&b, "  %s: %d\n", lvl, n)
			}
		}
	}
	if len(ips) > 0 {
		type kv struct {
			k string
			v int
		}
		var top []kv
		for k, v := range ips {
			top = append(top, kv{k, v})
		}
		sort.Slice(top, func(i, j int) bool { return top[i].v > top[j].v })
		b.WriteString("أكتر IPs تكرارا:\n")
		for i, e := range top {
			if i >= 10 {
				break
			}
			fmt.Fprintf(&b, "  %s: %d مرة\n", e.k, e.v)
		}
	}
	return b.String(), nil
}

func unixTime(s string) (string, error) {
	s = strings.TrimSpace(s)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		// the other direction: parse a date and print its timestamp
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return fmt.Sprintf("unix: %d", t.Unix()), nil
		}
		return "", fmt.Errorf("مش رقم ولا تاريخ RFC3339 مفهوم")
	}
	if n > 1e12 { // milliseconds
		return fmt.Sprintf("بالمللي ثانية: %s (UTC)", time.UnixMilli(n).UTC().Format("2006-01-02 15:04:05")), nil
	}
	return fmt.Sprintf("بالثواني: %s (UTC)", time.Unix(n, 0).UTC().Format("2006-01-02 15:04:05")), nil
}

func (g *Gateway) registerToolkit(mux *http.ServeMux) {
	mux.HandleFunc("/api/tools/run", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Tool, Input, Extra string }
		if !readJSONBody(w, r, &in) {
			return
		}
		jsonOut(w, runTool(in.Tool, in.Input, in.Extra))
	})
	mux.HandleFunc("/api/tools/list", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, map[string]any{"tools": toolList})
	})
	mux.HandleFunc("/api/tools/explain", func(w http.ResponseWriter, r *http.Request) {
		t := r.URL.Query().Get("tool")
		if ex, ok := toolExplain[t]; ok {
			jsonOut(w, map[string]string{"tool": t, "explanation": ex})
			return
		}
		writeErr(w, 404, "أداة غير معروفة")
	})
	mux.HandleFunc("/api/skills", func(w http.ResponseWriter, r *http.Request) {
		type row struct {
			ID, Title string
		}
		var out []row
		for _, m := range skillModules {
			out = append(out, row{m.ID, m.Title})
		}
		packs, entries := libStats()
		jsonOut(w, map[string]any{"skills": out, "packs": packs, "entries": entries, "tools": len(toolList)})
	})
	mux.HandleFunc("/api/library/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		packs, entries := libStats()
		jsonOut(w, map[string]any{"results": libSearch(q, 8), "packs": packs, "entries": entries})
	})
}
