package app

import "net/http"

// registerStreamD wires every Stream D endpoint. The merge step adds one line in
// extras.go: g.registerStreamD(mux)
func (g *Gateway) registerStreamD(mux *http.ServeMux) {
	g.registerPlayground(mux)
	g.registerDebate(mux)
	g.registerCompaction(mux)
	g.registerPersonas(mux)
	g.registerPromptLib(mux)
	g.registerDepSuggest(mux)
	g.registerProjectSecrets(mux)
	g.registerExplain(mux)
	g.registerChatUndo(mux)
	g.registerCostEstimate(mux)
	g.registerResetCalendar(mux)
	g.registerLanAccess(mux)
	g.registerAccountImport(mux)
	g.registerProjectStats(mux)
	g.registerArtifacts(mux)
	g.registerMsgTime(mux)
	g.registerProviderIcons(mux)
	g.registerLimitBars(mux)
	g.registerWhatsNew(mux)
	g.registerDataSize(mux)
	g.registerSounds(mux)
	g.registerShortcuts(mux)
	g.registerSettingsExport(mux)
	g.registerLangToggle(mux)
	g.registerCapNotes(mux)
	g.registerRetryPolicy(mux)
	g.registerErrExplain(mux)
	g.registerArchive(mux)
	g.registerItemNotes(mux)
	g.registerHealthAll(mux)
}
