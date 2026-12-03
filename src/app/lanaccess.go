package app

// D12: LAN access helper. Detects the local IP and shows a clear security warning.
// It never opens a port or changes the listen address by itself.

import (
	"net"
	"net/http"
	"sort"
	"strings"
)

func sdIsPrivateV4(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
		return false
	}
	return ip4[0] == 10 || (ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31) || (ip4[0] == 192 && ip4[1] == 168)
}

func sdLocalIPs(addrs []net.Addr) []string {
	var out []string
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip != nil && sdIsPrivateV4(ip) {
			out = append(out, ip.String())
		}
	}
	sort.Strings(out)
	return out
}

func (g *Gateway) registerLanAccess(mux *http.ServeMux) {
	g.regAPI(mux, "/api/d/lan", func(w http.ResponseWriter, r *http.Request) {
		addrs, _ := net.InterfaceAddrs()
		ips := sdLocalIPs(addrs)
		host, port, _ := net.SplitHostPort(listenAddr)
		loop := isLocalHost(host)
		hasKey := g.getSettings().GatewayKeyEnc != ""
		warn := []string{
			"الوصول من الشبكة المحلية معناه إن أي جهاز على نفس الـ Wi-Fi يقدر يبعت طلبات للبوابة.",
			"استخدم شبكة بيتك الموثوقة بس، مش Wi-Fi عام.",
		}
		if !hasKey {
			warn = append(warn, "مفيش gateway key متظبط، فالأجهزة التانية هتترفض لحد ما تحدد مفتاح.")
		}
		var urls []string
		for _, ip := range ips {
			urls = append(urls, "http://"+ip+":"+port)
		}
		status := "التطبيق شغال على الجهاز ده بس (loopback). المساعد ده مش بيفتح بورت لوحده."
		if !loop {
			status = "التطبيق متظبط يسمع على عنوان تاني: " + host
		}
		if len(ips) == 0 {
			status += " مالقيتش IP محلي على شبكة خاصة."
		}
		jsonOut(w, map[string]any{"ok": true, "loopback_only": loop, "ips": ips, "urls": urls, "port": port,
			"gateway_key_set": hasKey, "status": strings.TrimSpace(status), "warnings": warn, "opens_port": false})
	})
}
