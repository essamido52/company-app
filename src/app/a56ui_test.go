package app

// 56: "the UI has everything I said, not five pages". The page is one file, so nothing
// forces its parts to agree: a nav entry can point at a page function that was renamed, a
// button can call a function that no longer exists, and code can write into an id that no
// page renders. This test holds those three edges together and says the UI is wider than
// a handful of pages.

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestUIHasEveryPageEveryButtonAndEveryIdItUses(t *testing.T) {
	s := uiIndex(t)
	script := uiScript(t, s)

	// 1. the side menu is a real set of pages, each with the function that draws it
	navBlock := regexp.MustCompile(`(?s)const NAV=\[(.*?)\];`).FindStringSubmatch(script)
	if navBlock == nil {
		t.Fatal("the page has no NAV list, so there is no side menu to check")
	}
	keys := regexp.MustCompile(`\['([a-z0-9]+)'`).FindAllStringSubmatch(navBlock[1], -1)
	if len(keys) < 15 {
		t.Fatalf("56: the UI must be more than a handful of pages, found %d in the menu", len(keys))
	}
	var noPage []string
	for _, k := range keys {
		handled := strings.Contains(script, "cur=='"+k[1]+"'") || strings.Contains(script, `cur=="`+k[1]+`"`) ||
			regexp.MustCompile(`(async )?function `+k[1]+`\(`).MatchString(script)
		if !handled {
			noPage = append(noPage, k[1])
		}
	}
	if len(noPage) > 0 {
		t.Fatalf("56: the menu offers these pages and draw() never draws them: %v", noPage)
	}

	// 2. every button in the markup calls a function that exists
	handlers := map[string]bool{}
	for _, m := range regexp.MustCompile(`onclick="([A-Za-z_$][A-Za-z0-9_$]*)\(`).FindAllStringSubmatch(s, -1) {
		handlers[m[1]] = true
	}
	var dead []string
	for f := range handlers {
		if !regexp.MustCompile(`(async )?function `+regexp.QuoteMeta(f)+`\(`).MatchString(script) &&
			!regexp.MustCompile(`(const|let|var) `+regexp.QuoteMeta(f)+`\s*=`).MatchString(script) {
			dead = append(dead, f)
		}
	}
	sort.Strings(dead)
	if len(dead) > 0 {
		t.Fatalf("56: these buttons call a function that is not in the page: %v", dead)
	}
	if len(handlers) < 60 {
		t.Fatalf("56: only %d wired buttons in the whole page, that is not the UI the item asked for", len(handlers))
	}

	// 3. every id the code reads or writes is one the page really has (in the markup or
	//    created by the code itself), unless the code checks that it exists first
	var missing []string
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\$\('([A-Za-z0-9_]+)'\)`).FindAllStringSubmatch(script, -1) {
		id := m[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		inMarkup := strings.Contains(s, `id="`+id+`"`)
		created := strings.Contains(script, `.id='`+id+`'`) || strings.Contains(script, `.id="`+id+`"`)
		guarded := strings.Contains(script, `if($('`+id+`'))`) || strings.Contains(script, `if(!$('`+id+`'))`) ||
			strings.Contains(script, `&&$('`+id+`')`) || strings.Contains(script, `&& $('`+id+`')`)
		if !inMarkup && !created && !guarded {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("56: the page code touches ids that no page renders and nothing creates: %v", missing)
	}
}

// uiScript returns the page's own script, which is where the page functions live.
func uiScript(t *testing.T, page string) string {
	t.Helper()
	blocks := regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`).FindAllStringSubmatch(page, -1)
	if len(blocks) == 0 {
		t.Fatal("the page has no script block")
	}
	return blocks[len(blocks)-1][1]
}
