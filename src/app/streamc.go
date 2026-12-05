package app

// Stream C: the second wave. Each item has its own file and its own test file.
// This file holds the one registration function the merger calls from extras.go,
// plus the few helpers that more than one Stream C file needs.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// scHint is the neutral answer for an unconfigured state: it is not a red error,
// it says what is missing and what to do about it.
type scHint struct {
	OK     bool   `json:"ok"`
	Hint   string `json:"hint"`
	HintEN string `json:"hint_en,omitempty"`
}

func scNeutral(ar, en string) scHint { return scHint{OK: false, Hint: ar, HintEN: en} }

// scDataFile is a file inside data/.
func scDataFile(g *Gateway, name string) string { return filepath.Join(g.P.Data(), name) }

// scProjectRoot is the folder that holds every project.
func scProjectRoot(g *Gateway) string { return filepath.Join(g.P.Root, "projects") }

func scValidProject(p string) bool { return projectNameRe.MatchString(p) }

// scProjectDir returns the project folder after checking the name.
func scProjectDir(g *Gateway, p string) (string, error) {
	if !scValidProject(p) {
		return "", errors.New("اسم المشروع غير سليم (حروف إنجليزي وأرقام وشرطة بس)")
	}
	return filepath.Join(g.P.Root, "projects", p), nil
}

// scSafeRel joins rel under root and refuses anything that leaves root:
// absolute paths, "..", or a path that resolves outside after cleaning.
func scSafeRel(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("مسار فاضي")
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", errors.New("مسار مطلق مرفوض: " + rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("مسار خارج المشروع: " + rel)
	}
	// .git and the other version-control folders are not project source: writing
	// there rewrites hooks and remotes, which runs code on the next git command.
	first := clean
	if i := strings.IndexAny(first, `\/`); i > 0 {
		first = first[:i]
	}
	switch strings.ToLower(first) {
	case ".git", ".hg", ".svn":
		return "", errors.New("مش مسموح نكتب جوه " + first + ": ده مش كود المشروع")
	}
	return confinePath(root, rel)
}

// scWriteAtomic writes through a temp file so a crash never leaves half a file.
func scWriteAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// scRelSlash is a project-relative path with forward slashes for display.
func scRelSlash(root, full string) string {
	r, err := filepath.Rel(root, full)
	if err != nil {
		return full
	}
	return filepath.ToSlash(r)
}

// registerStreamC wires every Stream C endpoint. The merger adds this one line
// to extras.go; nothing else in the tree is touched.
func (g *Gateway) registerStreamC(mux *http.ServeMux) {
	g.regAPI(mux, "/api/patch/apply", g.handlePatchApply)
	g.regAPI(mux, "/api/patch/format", g.handlePatchFormat)
	g.regAPI(mux, "/api/diff/preview", g.handleDiffPreview)
	g.regAPI(mux, "/api/diff/apply", g.handleDiffApply)
	g.regAPI(mux, "/api/diff/undo", g.handleDiffUndo)
	g.regAPI(mux, "/api/diff/list", g.handleDiffList)
	g.regAPI(mux, "/api/git/milestone", g.handleGitMilestone)
	g.regAPI(mux, "/api/git/log", g.handleGitLog)
	g.regAPI(mux, "/api/websearch/settings", g.handleWebSearchSettings)
	g.regAPI(mux, "/api/run/log", g.handleRunLog)
	g.regAPI(mux, "/api/run/logs", g.handleRunLogs)
	g.regAPI(mux, "/api/vision/compare", g.handleVisionCompare)
	g.regAPI(mux, "/api/usage/history", g.handleUsageHistory)
	g.regAPI(mux, "/api/notify", g.handleNotify)
	g.regAPI(mux, "/api/tray", g.handleTray)
	g.regAPI(mux, "/api/engine/maxtokens", g.handleEngineMaxTokens)
	g.regAPI(mux, "/api/sources/check", g.handleSourcesCheck)
	g.regAPI(mux, "/api/check/halluc", g.handleHallucCheck)
	g.regAPI(mux, "/api/d/productivity", g.handleProductivity)
	g.regAPI(mux, "/api/project/autobuild", g.handleAutoBuild)
	g.regAPI(mux, "/api/d/rafeeq-catalog", g.handleRafeeqCatalog)
	g.regAPI(mux, "/api/d/eng-tools", g.handleEngTools)
	g.regAPI(mux, "/api/d/rafeeq-log", g.handleRafeeqLogOwner)
	g.regAPI(mux, "/api/quick-ask", g.handleQuickAsk)
	g.regAPI(mux, "/api/templates", g.handleTemplates)
	g.regAPI(mux, "/api/templates/apply", g.handleTemplateApply)
	g.regAPI(mux, "/api/plugin-tools", g.handlePluginTools)
	g.regAPI(mux, "/api/plugin-tools/run", g.handlePluginToolRun)
	g.regAPI(mux, "/api/schedule", g.handleSchedule)
	g.regAPI(mux, "/api/schedule/tick", g.handleScheduleTick)
	g.regAPI(mux, "/api/clipboard/analyze", g.handleClipboardAnalyze)
	g.regAPI(mux, "/api/uploads", g.handleUploads)
	g.regAPI(mux, "/api/md/render", g.handleMarkdownRender)
	g.regAPI(mux, "/api/codeblocks", g.handleCodeBlocks)
	g.regAPI(mux, "/api/request/state", g.handleRequestState)
	g.regAPI(mux, "/api/request/stop", g.handleRequestStop)
	g.regAPI(mux, "/api/pins", g.handlePins)
	g.regAPI(mux, "/api/notes", g.handleNotes)
	g.regAPI(mux, "/api/uiprefs", g.handleUIPrefs)
	g.regAPI(mux, "/api/autostart", g.handleAutostart)
	g.regAPI(mux, "/api/accounts/bulk", g.handleBulkAdd)
	g.regAPI(mux, "/api/health/heatmap", g.handleHealthHeatmap)
	g.regAPI(mux, "/api/context/meter", g.handleContextMeter)
	g.regAPI(mux, "/api/readme/gen", g.handleReadmeGen)
	g.regAPI(mux, "/api/changelog", g.handleChangelog)
	g.regAPI(mux, "/api/chat/export-md", g.handleChatExportMD)
	g.regAPI(mux, "/api/runs/compare", g.handleRunCompare)
	g.regAPI(mux, "/api/filepicker", g.handleFilePicker)
}
