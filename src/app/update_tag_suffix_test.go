package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 164: release tags carry a letter suffix when a release is re-published
// (native-win-144q, native-win-144ab). The version number is the first run of digits in the
// name, and everything after it is a suffix that does not change the number.
func TestTagSuffixNumReadsTheLeadingNumber(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"144q", 144, true},
		{"144ab", 144, true},
		{"145", 145, true},
		{"144", 144, true},
		{"7", 7, true},
		{"q144", 144, true},
		{"x", 0, false},
		{"", 0, false},
		{"-", 0, false},
	}
	for _, c := range cases {
		got, ok := tagSuffixNum(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("tagSuffixNum(%q) = %d,%v want %d,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestNativeTagNumAcceptsAReleaseSuffix(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"native-win-144q", 144, true},
		{"native-win-145", 145, true},
		{"native-win-144", 144, true},
		{"native-win-144ab", 144, true},
		{"native-win-x", 0, false},
		{"native-win-", 0, false},
		{"", 0, false},
		{"v0.12.4", 0, false},
		{"0.12.4", 0, false},
	}
	for _, c := range cases {
		got, ok := nativeTagNum(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("nativeTagNum(%q) = %d,%v want %d,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// The comparison itself, both directions, on the names the publisher really uses. A name
// with no number is never newer than anything, in either position.
func TestTagComparisonWithReleaseSuffixes(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"native-win-144q", "native-win-145", false}, // 144q is older than 145
		{"native-win-145", "native-win-144q", true},  // and 145 is newer than 144q
		{"native-win-144", "native-win-144q", false}, // same number: nothing to install
		{"native-win-144q", "native-win-144", false},
		{"native-win-144q", "native-win-144ab", false}, // both 144
		{"native-win-144q", "native-win-143", true},
		{"native-win-x", "native-win-144q", false}, // no digits: never newer
		{"native-win-x", "", false},
		{"native-win-144q", "native-win-x", true}, // a real number beats an unreadable tag
		{"", "", false},
	}
	for _, c := range cases {
		if got := tagBetter(c.a, c.b); got != c.want {
			t.Errorf("tagBetter(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// newer() is the semver comparison. A name it cannot read is never newer, and it does not
// panic or compare half a version.
func TestNewerWithUnreadableNames(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"", "", false},
		{"", "0.12.4", false},
		{"0.12.4", "", false},
		{"native-win-144q", "native-win-145", false},
		{"native-win-145", "native-win-144q", false},
		{"0.13.0", "0.12.4", true},
		{"0.12.4", "0.13.0", false},
	}
	for _, c := range cases {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// The feed keeps the published names: the number orders them, the name is what the API is
// asked for.
func TestAtomTagNamesKeepTheReleaseSuffix(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>native-win-144ab</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/native-win-144ab"/></entry>
  <entry><title>native-win-145</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/native-win-145"/></entry>
  <entry><title>native-win-144q</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/native-win-144q"/></entry>
  <entry><title>winbuild-144</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/winbuild-144"/></entry>
</feed>`
	got := atomTagNames([]byte(feed), "native-win-")
	want := []string{"native-win-145", "native-win-144ab", "native-win-144q"}
	if len(got) != len(want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("want %v, got %v", want, got)
		}
	}
	// the numbers still line up with the names
	for _, tag := range got {
		if _, ok := nativeTagNum(tag); !ok {
			t.Fatalf("%q must read as a number", tag)
		}
	}
	// winbuild-144 is a different prefix and must not leak in
	if strings.Contains(strings.Join(got, " "), "winbuild") {
		t.Fatalf("winbuild tags are not native tags: %v", got)
	}
}

// The whole check on a feed whose newest release is a re-release. Rebuilding the tag from
// the number asked the API for native-win-144, which does not exist: the answer was 404 and
// the app said "no new version". The published name has to be used as it is.
func TestFeedCheckUsesThePublishedTagWithSuffix(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>native-win-144q</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/native-win-144q"/></entry>
</feed>`
	want := assetNames()[0]
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			fmt.Fprint(w, feed)
			return
		}
		asked = append(asked, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/releases/tags/native-win-144q") {
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "native-win-144q",
				"body":     "re-release",
				"assets": []map[string]string{
					{"name": want, "browser_download_url": "http://x/a.zip"},
					{"name": want + ".sha256", "browser_download_url": "http://x/a.zip.sha256"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound) // native-win-144 and anything else
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldV := Version
	Version = "native-win-143" // one behind the re-release
	defer func() { Version = oldV }()
	cfg := UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"}
	info, ok := g.checkUpdateFeed(cfg, UpdateInfo{Current: Version}, true)
	if !ok {
		t.Fatalf("the feed answered, so the check must not fall back to the API floor")
	}
	if !info.Available || info.Latest != "native-win-144q" {
		t.Fatalf("a re-release must be offered under its own name, got %+v (asked %v)", info, asked)
	}
	for _, u := range asked {
		if strings.HasSuffix(u, "/tags/native-win-144") {
			t.Fatalf("the check asked for a tag that does not exist: %v", asked)
		}
	}
	// already on that number: the same number with a suffix is not an upgrade, so nothing
	// is offered and no request is spent
	Version = "native-win-144q"
	info2, ok2 := g.checkUpdateFeed(cfg, UpdateInfo{Current: Version}, true)
	if !ok2 || info2.Available {
		t.Fatalf("the same number must not be offered again: %+v", info2)
	}
}

// Same defect on the download path: the candidate tags must be the published ones, so the
// asset probe hits native-win-144q and not a made-up native-win-144.
func TestAtomCandidatesProbeThePublishedTag(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>native-win-144q</title>
    <link rel="alternate" type="text/html" href="https://github.com/o/r/releases/tag/native-win-144q"/></entry>
</feed>`
	probed := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/releases.atom") {
			fmt.Fprint(w, feed)
			return
		}
		probed = append(probed, r.URL.Path)
		if strings.Contains(r.URL.Path, "/releases/download/native-win-144q/") {
			w.WriteHeader(302)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	g, err := newTestGateway(t, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	oldV := Version
	Version = "native-win-143"
	defer func() { Version = oldV }()
	rels, err := g.fetchReleasesAtom(UpdateConfig{APIBase: srv.URL, WebBase: srv.URL, Repo: "o/r"})
	if err != nil {
		t.Fatalf("a re-release with real assets must be found: %v", err)
	}
	if len(rels) != 1 || rels[0].Tag != "native-win-144q" {
		t.Fatalf("want native-win-144q, got %+v", rels)
	}
	if len(rels[0].Assets) == 0 || !strings.Contains(rels[0].Assets[0].URL, "/native-win-144q/") {
		t.Fatalf("the asset URL must be built from the published tag: %+v", rels[0].Assets)
	}
}
