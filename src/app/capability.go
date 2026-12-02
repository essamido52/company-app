package app

// Capability filter: the general chat/code pool keeps only models useful for
// language, search, code, analysis/reasoning and security fixing. Audio, embedding,
// moderation and enterprise/admin-only models are dropped completely (never called
// AND removed from the cached model lists). Image and video models are NOT dropped:
// they are gated into a media list that ONLY the design phase and the
// marketing/social module may use, and are hidden from the general pool.

import (
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type capCounts struct {
	Video      int    `json:"video"` // gated: marketing/social module only
	Image      int    `json:"image"` // gated: design phase and marketing only
	Audio      int    `json:"audio"`
	Embedding  int    `json:"embedding"`
	Moderation int    `json:"moderation"`
	Enterprise int    `json:"enterprise"`
	Updated    string `json:"updated"`
}

func (g *Gateway) capPath() string { return filepath.Join(g.P.Data(), "capability.json") }

var (
	capVideoRe = regexp.MustCompile(`(?i)(sora|veo|runway|video|luma|pika|kling|wan2|hunyuan-video|cogvideo)`)
	capImageRe = regexp.MustCompile(`(?i)(dall[-_]?e|diffusion|flux|imagen|image[-_]?gen|stable[-_]?image|sdxl|midjourney|recraft|ideogram|playground[-_]?v|kolors|pixart)`)
	capAudioRe = regexp.MustCompile(`(?i)(whisper|tts|speech|asr|parakeet|riva|transcri|audio|voice|music|bark|xtts)`)
	capEmbedRe = regexp.MustCompile(`(?i)(embed|rerank|clip|bge[-_]|e5[-_]|gte[-_])`)
	capModRe   = regexp.MustCompile(`(?i)(guard|moderation|safety[-_]?guard|shield)`)
	capEntRe   = regexp.MustCompile(`(?i)(enterprise|[-_]admin|internal[-_]?only|corp[-_]?)`)
)

// capCategory classifies a model id by capability. "" means useful: keep it.
// "image" and "video" are gated, not dropped: they move to the media list that only
// the design phase and the marketing/social module may use, never chat or code.
func capCategory(id string) string {
	switch {
	case capVideoRe.MatchString(id):
		return "video"
	case capImageRe.MatchString(id):
		return "image"
	case capAudioRe.MatchString(id):
		return "audio"
	case capEmbedRe.MatchString(id):
		return "embedding"
	case capModRe.MatchString(id):
		return "moderation"
	case capEntRe.MatchString(id):
		return "enterprise"
	}
	return ""
}

// filterUseful splits fetched models into useful ones (kept for chat/code) and
// gated media models (image/video: design phase and marketing only). Everything else
// (audio/embedding/moderation/enterprise/niche) is dropped here, so it never reaches
// the model lists, the probe or the dashboard. pruneModels does the full-inventory
// count and removal.
func (g *Gateway) filterUseful(ids []string) (useful, media []string) {
	for _, id := range ids {
		switch capCategory(id) {
		case "image", "video":
			media = append(media, id)
			continue
		case "audio", "embedding", "moderation", "enterprise":
			continue
		}
		if g.tierOfName(id) == -1 {
			continue
		}
		useful = append(useful, id)
	}
	return useful, media
}

func (g *Gateway) saveCapCounts(c capCounts) {
	g.capMu.Lock()
	g.capDropped = c
	g.capMu.Unlock()
	os.MkdirAll(g.P.Data(), 0o755)
	writeJSON(g.capPath(), c)
}

func (g *Gateway) loadCapCounts() {
	var c capCounts
	if readJSON(g.capPath(), &c) == nil {
		g.capMu.Lock()
		g.capDropped = c
		g.capMu.Unlock()
	}
}

// pruneModels removes dropped-capability models from every provider's model list and
// from the cache file, as if they never existed. Image/video models move to the
// gated media list. It runs on startup and after every refresh, so lists from older
// versions get cleaned.
func (g *Gateway) pruneModels() {
	counts := capCounts{Updated: time.Now().Format("2006-01-02 15:04")}
	g.mu.Lock()
	for pid, ms := range g.Models {
		var kept []string
		for _, m := range ms {
			switch capCategory(m) {
			case "video":
				counts.Video++
				g.DesignModels[pid] = mergeModels(g.DesignModels[pid], []string{m})
			case "image":
				counts.Image++
				g.DesignModels[pid] = mergeModels(g.DesignModels[pid], []string{m})
			case "audio":
				counts.Audio++
			case "embedding":
				counts.Embedding++
			case "moderation":
				counts.Moderation++
			case "enterprise":
				counts.Enterprise++
			default:
				kept = append(kept, m)
			}
		}
		g.Models[pid] = kept
	}
	g.mu.Unlock()
	g.saveCapCounts(counts)
	writeJSON(g.P.ModelCache(), g.Models)
	writeJSON(g.designPath(), g.DesignModels)
}

// designPath is the gated media model list (image/video per provider). Only the
// design phase and the marketing/social module may use it; nothing else reads it.
func (g *Gateway) designPath() string { return filepath.Join(g.P.Data(), "models-design.json") }

func (g *Gateway) loadDesignModels() {
	var m map[string][]string
	if readJSON(g.designPath(), &m) == nil && m != nil {
		g.mu.Lock()
		g.DesignModels = m
		g.mu.Unlock()
	}
}
