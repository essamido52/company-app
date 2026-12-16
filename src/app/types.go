package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Provider describes one free-tier API provider (OpenAI-compatible chat endpoint).
type Provider struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	BaseURL        string   `json:"base_url"` // may contain {account_id}
	Enabled        bool     `json:"enabled"`
	LimitScope     string   `json:"limit_scope"`     // "account" = one limit for the whole account, "model" = limit per model
	RotateAccounts bool     `json:"rotate_accounts"` // false = only the first account is used (opt-in, e.g. Groq)
	FreeFilter     string   `json:"free_filter"`     // "openrouter_free", "pricing", "all"
	StaticModels   []string `json:"static_models,omitempty"`
	Keyless        bool     `json:"keyless,omitempty"` // works with no account and no key at all
	ExtraFields    []string `json:"extra_fields,omitempty"`
	Terms          string   `json:"terms,omitempty"`      // owner-recorded terms status: allowed/limited/unknown
	TermsURL       string   `json:"terms_url,omitempty"`  // where the owner read it
	TermsDate      string   `json:"terms_date,omitempty"` // when it was checked
	CooldownSec    int      `json:"cooldown_sec"`
	Note           string   `json:"note"`
	Signup         string   `json:"signup,omitempty"`  // where the user creates the account/key
	Steps          string   `json:"steps,omitempty"`   // short signup how-to shown when there is no account yet
	Unlocks        string   `json:"unlocks,omitempty"` // the strong free models this source unlocks
}

// Account is one API key of one provider, created by the user.
type Account struct {
	ID       string            `json:"id"`
	Provider string            `json:"provider"`
	Label    string            `json:"label"`
	Key      string            `json:"key"`
	Extra    map[string]string `json:"extra,omitempty"`
	Enabled  bool              `json:"enabled"`
	// Verified means the provider itself accepted this key at an endpoint that rejects a
	// wrong one. False means "not checked", never "wrong".
	Verified bool `json:"verified,omitempty"`
}

// TierRule maps a model id pattern to a tier. 1..3 strong (1 = top), 9 weak.
type TierRule struct {
	Match string `json:"match"`
	Tier  int    `json:"tier"`
}

type TierFile struct {
	Version int        `json:"version,omitempty"`
	Comment string     `json:"comment"`
	Rules   []TierRule `json:"rules"`
}

type Paths struct {
	Root string
}

func (p Paths) Config() string     { return filepath.Join(p.Root, "config") }
func (p Paths) Data() string       { return filepath.Join(p.Root, "data") }
func (p Paths) Providers() string  { return filepath.Join(p.Config(), "providers.json") }
func (p Paths) Tiers() string      { return filepath.Join(p.Config(), "models.json") }
func (p Paths) Accounts() string   { return filepath.Join(p.Config(), "accounts.enc") }
func (p Paths) MasterKey() string  { return filepath.Join(p.Data(), "master.key") }
func (p Paths) Logs() string       { return filepath.Join(p.Data(), "logs") }
func (p Paths) ModelCache() string { return filepath.Join(p.Data(), "models-cache.json") }

// ModelsScan holds when each provider's model list was last read, and how it went.
func (p Paths) ModelsScan() string { return filepath.Join(p.Data(), "models-scan.json") }
func (p Paths) State() string      { return filepath.Join(p.Data(), "state.json") }
func (p Paths) Settings() string   { return filepath.Join(p.Data(), "settings.json") }
func (p Paths) SemCache() string   { return filepath.Join(p.Data(), "sem-cache.json") }

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// runtime state

type accState struct {
	LastError string    `json:"last_error,omitempty"`
	LastOK    time.Time `json:"last_ok,omitempty"`
	Invalid   bool      `json:"invalid,omitempty"`
	Requests  int       `json:"requests"`
	Failures  int       `json:"failures"`
}

type Gateway struct {
	poll pollState // Pollinations limiter (pollinations.go)
	P    Paths
	mu   sync.Mutex
	// ownerToken is minted once per process and handed only to the app's own page;
	// the actions that start a program on this machine require it back.
	ownerToken string
	// updateSrcOverride lets a test point the updater at its own server. A real
	// build keeps the update source pinned (see update.go).
	updateSrcOverride bool
	// bg tracks the writes the program starts in the background (state, view
	// logs), so a test can wait for them instead of removing the folder under a
	// writer that is still running.
	bg sync.WaitGroup
	// closing stops new background writes once the gateway is being torn down.
	closing atomic.Bool
	// ownMem is the store newGateway opened; Close releases it even if Mem was swapped.
	ownMem          *Memory
	Providers       []Provider
	apiRoutes       []string
	mux             http.Handler // z250: بيتبني مرة واحدة في newGateway
	toolDir         string       // z252: مجلد أدوات البرنامج، ثابت بعد البناء
	guardMu         sync.Mutex
	guardSvc        *Guard // z261: خدمة المراقبة المحلية
	Accounts        []Account
	Tiers           []TierRule
	Models          map[string][]string // provider id -> model ids
	DesignModels    map[string][]string // provider id -> image models, design phase only (never chat/code)
	cool            map[string]time.Time
	strikes         map[string]int
	usage           map[string]int
	paidBlocked     map[string]bool // provider/model permanently excluded (billing error seen)
	modelPaid       map[string]bool // provider/model اللي سعره معروف إنه مش صفر (z241)
	dropped         map[string]bool
	settings        appSettings
	lastHousekeep   string
	semMu           sync.Mutex
	semCache        semCacheStore
	chatIdxMu       sync.Mutex // chat search index cache, so a search does not rebuild from disk
	chatIdxSig      string
	chatIdxDocs     []chatSearchDoc
	chatIdxSess     int
	chatIdxAt       time.Time
	chatIdxHits     int
	chatIdxBuilds   int
	acc             map[string]*accState
	Now             func() time.Time
	client          httpDoer
	logMu           sync.Mutex
	Mem             *Memory
	lastUpdate      UpdateInfo
	lastCheckAt     time.Time
	lastApply       string // what the last auto-install attempt did (ok or the failure reason)
	lastApplyAt     time.Time
	appliedVersion  string
	swapTries       int  // how many times a staged bundle has been retried on start
	handoffConsumed bool // a staged hand-off was consumed this session, so saveState may drop it
	appliedAt       time.Time
	checkMu         sync.Mutex // guards checkFlight
	checkFlight     *updateCheckFlight
	updState        string // live update-apply step, shown in settings (see setUpdateState)
	updStateAt      time.Time
	swapRechecks    int   // how many times the swap verdict has been asked for again
	dlGot, dlTotal  int64 // update download progress in bytes (total -1 until the server says)
	probe           *probeState
	benchSt         *benchState
	lastProbe       time.Time
	lastUsed        string // the model that last answered a real request (the active model)
	lastUsedProv    string
	needRouterKey   bool
	routerKeyAt     time.Time // when the 9Router probe last found it answering without a usable key
	envCache        []EnvItem
	envAt           time.Time
	envBusy         bool
	lastCleanup     cleanupResult
	lastCheckLine   string
	lastCheckLogAt  time.Time
	Eng             *Engine
	bench           map[string]BenchRes
	benchMu         sync.RWMutex
	capDropped      capCounts
	capMu           sync.Mutex
	lastImport      importResult
	importSig       string
	mcp             *mcpState
	scout           *scoutState
	inv             invState
	invMu           sync.Mutex
	modelsAt        map[string]string // provider id -> "when · result" of the last model list read
	mh              mhState
	mhMu            sync.Mutex
	nfURL           string // test override for the public list address
	reqMu           sync.Mutex
	reqLog          []reqRec // the last model calls, for the owner to inspect
	// 175: آخر نبضة من الباك-إند، عشان الـAPI يقول الوقت والـpid بصدق.
	beatMu   sync.Mutex
	lastBeat Beat
}
