package app

import (
	"net"
	"reflect"
	"testing"
)

func TestStreamD_LanAccess(t *testing.T) {
	mk := func(s string) net.Addr { ip, n, _ := net.ParseCIDR(s); n.IP = ip; return n }
	got := sdLocalIPs([]net.Addr{mk("127.0.0.1/8"), mk("192.168.1.20/24"), mk("10.0.0.5/8"), mk("8.8.8.8/24"), mk("172.20.1.1/16"), mk("172.32.0.1/16"), mk("169.254.1.1/16"), mk("::1/128")})
	if !reflect.DeepEqual(got, []string{"10.0.0.5", "172.20.1.1", "192.168.1.20"}) {
		t.Fatalf("%v", got)
	}
	g := sdTestGW(t)
	c, o := sdDo(t, sdMux(g), "GET", "/api/d/lan", nil)
	if c != 200 || o["opens_port"] != false || o["gateway_key_set"] != false {
		t.Fatalf("%d %v", c, o)
	}
	if len(o["warnings"].([]any)) < 3 {
		t.Fatal("must warn that no key is set")
	}
}
