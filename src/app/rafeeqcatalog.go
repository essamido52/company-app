package app

// 220: what a friend sees inside Rafeeq. The mini version shows every provider and
// every add-on by name, grouped in sections, so the friend can pick without ever
// touching a key. The catalog is built from the owner's own lists and carries names,
// counts and on/off state only: no key, no path, no account id.

import (
	"net/http"
	"sort"
)

type rafeeqItem struct {
	Name  string `json:"name"`
	Note  string `json:"note,omitempty"`
	Count int    `json:"count,omitempty"`
	On    bool   `json:"on"`
}

type rafeeqSection struct {
	Title string       `json:"title"`
	Note  string       `json:"note,omitempty"`
	Items []rafeeqItem `json:"items"`
}

func (g *Gateway) rafeeqCatalog() []rafeeqSection {
	g.mu.Lock()
	provs := append([]Provider(nil), g.Providers...)
	models := map[string][]string{}
	for k, v := range g.Models {
		models[k] = append([]string(nil), v...)
	}
	g.mu.Unlock()

	sort.Slice(provs, func(i, j int) bool { return provs[i].Name < provs[j].Name })
	provSection := rafeeqSection{
		Title: "المزودين",
		Note:  "بأسمائهم بس. المفاتيح والحسابات تفضل عند صاحب الجهاز ومش بتظهر هنا.",
	}
	for _, p := range provs {
		provSection.Items = append(provSection.Items, rafeeqItem{
			Name:  p.Name,
			Count: len(models[p.ID]),
			On:    p.Enabled,
			Note:  "موديل متاح",
		})
	}
	if len(provSection.Items) == 0 {
		provSection.Note = "لسه مفيش مزود مضاف على الجهاز ده."
	}

	tools, _ := scLoadPluginTools(g.P.Data())
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	toolSection := rafeeqSection{
		Title: "الإضافات والأدوات",
		Note:  "الأدوات اللي صاحب الجهاز ضافها، بأسمائها ووصفها.",
	}
	for _, t := range tools {
		toolSection.Items = append(toolSection.Items, rafeeqItem{Name: t.Name, Note: t.Description, On: t.Enabled})
	}
	if len(toolSection.Items) == 0 {
		toolSection.Note = "مفيش أدوات مضافة على الجهاز ده لسه."
	}

	return []rafeeqSection{provSection, toolSection}
}

func (g *Gateway) handleRafeeqCatalog(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, map[string]any{
		"sections": g.rafeeqCatalog(),
		"note":     "ده اللي صاحبك بيشوفه في رفيق: أسماء المزودين والأدوات وأقسامها، من غير أي مفتاح.",
	})
}
