package app

// Knowledge library: curated reference packs embedded in the exe (offline,
// zero setup). Two kinds of content: factual public data with permissive
// licenses (MITRE CWE Top 25, used with attribution; MITRE ATT&CK, Apache-2.0)
// and reference notes we wrote ourselves. The engine can inject matching
// entries into prompts so answers cite the library instead of guessing.

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
)

//go:embed library/packs.json
var packsJSON []byte

type libEntry struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Tactics string `json:"tactics,omitempty"`
	Body    string `json:"body"`
	Pack    string `json:"pack"`
	Domain  string `json:"domain"`
}

type libPack struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Domain  string     `json:"domain"`
	Entries []libEntry `json:"entries"`
}

var libPacks []libPack

func init() {
	var doc struct {
		Packs []libPack `json:"packs"`
	}
	if err := json.Unmarshal(packsJSON, &doc); err != nil {
		panic("library packs are broken: " + err.Error())
	}
	libPacks = doc.Packs
	for pi := range libPacks {
		for ei := range libPacks[pi].Entries {
			libPacks[pi].Entries[ei].Pack = libPacks[pi].ID
			libPacks[pi].Entries[ei].Domain = libPacks[pi].Domain
		}
	}
}

// libSearch scores entries by how many query words hit the key/title/body.
func libSearch(q string, limit int) []libEntry {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 || limit <= 0 {
		return nil
	}
	type hit struct {
		e libEntry
		s int
	}
	var hits []hit
	for _, p := range libPacks {
		for _, e := range p.Entries {
			hay := strings.ToLower(e.Key + " " + e.Title + " " + e.Body + " " + e.Domain + " " + e.Tactics)
			score := 0
			for _, w := range words {
				if len(w) < 2 {
					continue
				}
				if strings.Contains(strings.ToLower(e.Key), w) {
					score += 5
				}
				if strings.Contains(strings.ToLower(e.Title), w) {
					score += 3
				}
				if strings.Contains(hay, w) {
					score++
				}
			}
			if score > 0 {
				hits = append(hits, hit{e, score})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].s > hits[j].s })
	var out []libEntry
	for i, h := range hits {
		if i >= limit {
			break
		}
		out = append(out, h.e)
	}
	return out
}

// libContext renders top entries as prompt context for the engine.
func libContext(q string, limit int) string {
	entries := libSearch(q, limit)
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("From the built-in knowledge library (cite these, do not contradict them):\n")
	for _, e := range entries {
		b.WriteString("- [" + e.Key + "] " + e.Title + ": " + e.Body + "\n")
	}
	return b.String()
}

func libStats() (packs, entries int) {
	packs = len(libPacks)
	for _, p := range libPacks {
		entries += len(p.Entries)
	}
	return
}
