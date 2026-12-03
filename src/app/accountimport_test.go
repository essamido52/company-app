package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStreamD_AccountImportParse(t *testing.T) {
	txt := "\ufeffprovider,label,key\n# c\ngroq,Main,gsk_12345678\ngroq,Dup,gsk_12345678\nnope,x,abcdefghij\ngroq,short,abc\ngroq,onlytwo\ngroq\t,Tab,\tgsk_tabtab12\nold,Exists,existing123\n"
	rows := sdParseAccounts(txt, map[string]bool{"groq": true, "old": true}, map[string]bool{"old\x00existing123": true})
	st := []string{}
	for _, r := range rows {
		st = append(st, r.Status)
	}
	if strings.Join(st, ",") != "ok,duplicate,error,error,error,ok,duplicate" {
		t.Fatalf("%v %+v", st, rows)
	}
}

func TestStreamD_AccountImportHTTP(t *testing.T) {
	g := sdTestGW(t)
	if err := os_MkdirKey(t, g); err != nil {
		t.Fatal(err)
	}
	g.Providers = []Provider{{ID: "groq", Enabled: true}}
	m := sdMux(g)
	body := map[string]any{"text": "groq,A,gsk_aaaaaaaa\ngroq,B,gsk_bbbbbbbb\n"}
	_, o := sdDo(t, m, "POST", "/api/d/accounts/import", body)
	if o["importable"] != float64(2) || o["committed"] != false || len(g.Accounts) != 0 {
		t.Fatalf("preview must not save: %v", o)
	}
	b, _ := json.Marshal(o)
	if strings.Contains(string(b), "gsk_aaaaaaaa") {
		t.Fatal("key echoed back")
	}
	body["commit"] = true
	_, o = sdDo(t, m, "POST", "/api/d/accounts/import", body)
	if o["committed"] != true || len(g.Accounts) != 2 || !g.Accounts[0].Enabled {
		t.Fatalf("%v %+v", o, g.Accounts)
	}
	_, o = sdDo(t, m, "POST", "/api/d/accounts/import", body)
	if o["importable"] != float64(0) || len(g.Accounts) != 2 {
		t.Fatal("re-import must not duplicate")
	}
	if _, o = sdDo(t, m, "POST", "/api/d/accounts/import", map[string]any{"text": " "}); o["empty"] != true {
		t.Fatal("empty hint")
	}
}
