package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTagBetter(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"native-win-7", "native-win-1", true},
		{"native-win-1", "native-win-7", false},
		{"native-win-7", "native-win-7", false},
		{"native-win-7", "0.12.4", true}, // unversioned dev build: any native tag is newer
		{"v0.13.0", "0.12.4", true},
		{"0.12.4", "v0.12.4", false},
	}
	for _, c := range cases {
		if got := tagBetter(c.a, c.b); got != c.want {
			t.Errorf("tagBetter(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestCheckUpdateNetNativePicksNewest(t *testing.T) {
	rels := []map[string]any{
		{"tag_name": "native-win-1", "body": "old full release", "assets": []map[string]string{
			{"name": "Zaynox-windows-amd64-native.zip", "browser_download_url": "http://x/1.zip"},
			{"name": "Zaynox-windows-amd64-native.zip.sha256", "browser_download_url": "http://x/1.sha256"},
		}},
		{"tag_name": "native-win-7", "body": "newest prerelease", "assets": []map[string]string{
			{"name": "Zaynox-windows-amd64-native.zip", "browser_download_url": "http://x/7.zip"},
			{"name": "Zaynox-windows-amd64-native.zip.sha256", "browser_download_url": "http://x/7.sha256"},
		}},
		{"tag_name": "v0.12.3", "body": "classic only", "assets": []map[string]string{
			{"name": "Zaynox-windows-amd64.zip", "browser_download_url": "http://x/c.zip"},
		}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(rels)
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := NativeUI
	NativeUI = "1"
	defer func() { NativeUI = old }()
	want := assetNames()[0]
	for _, r := range rels {
		for _, a := range r["assets"].([]map[string]string) {
			if a["name"] == "Zaynox-windows-amd64-native.zip" {
				a["name"] = want
			}
			if a["name"] == "Zaynox-windows-amd64-native.zip.sha256" {
				a["name"] = want + ".sha256"
			}
		}
	}
	info := g.checkUpdateNetNative(UpdateConfig{APIBase: srv.URL, Repo: "o/r"}, UpdateInfo{Current: "0.12.4"})
	if info.Latest != "native-win-7" || !info.Available {
		t.Fatalf("want native-win-7 available, got %+v", info)
	}
	// on the newest build already: no update
	info2 := g.checkUpdateNetNative(UpdateConfig{APIBase: srv.URL, Repo: "o/r"}, UpdateInfo{Current: "0.12.4"})
	oldV := Version
	Version = "native-win-7"
	defer func() { Version = oldV }()
	_ = info2
	info3 := g.checkUpdateNetNative(UpdateConfig{APIBase: srv.URL, Repo: "o/r"}, UpdateInfo{Current: Version})
	if info3.Available {
		t.Fatalf("same tag must not be offered, got %+v", info3)
	}
}
