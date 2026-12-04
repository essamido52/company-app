# A18 status: the 60 approved add-ons, checked against the code (Dec 4 2026)

The line "none of the 60 exists" in approved-add-ons.md and in row A18 is wrong. Many are built
as a backend helper with an API and tests (the C and D series in app/*.go) and have no screen of
their own. This table is the real state. Evidence is the file and route in the tree; a screen
counts only if the route is called from app/ui/*.html (checked by grep, not by running every page).

Legend: API = backend + route + tests, no screen. UI = also called from a page.
PARTIAL = something real exists but not what the item says. NOT BUILT = nothing found.

## Group 1: features

| # | item | state | evidence / what is missing |
|---|------|-------|----------------------------|
| 1 | model playground | API | playground.go /api/d/playground, /api/ab/run |
| 2 | prompt library with variables | API | promptlib.go /api/d/prompts |
| 3 | branch a chat from any message | UI | /api/chat/branch copies the chat up to the message into a new project; ⑂ per message (Dec 4) |
| 4 | search across all projects | UI | /api/search/files searches every project's text files; card on the plan page (Dec 4) |
| 5 | scheduled tasks | API | scheduled.go /api/schedule |
| 6 | read results aloud | UI | 🔊 per message uses the browser speechSynthesis, nothing is sent out (Dec 4) |
| 7 | money value of the work if paid | UI | /api/d/cost-estimate card on the home page with the estimate caveat (Dec 4) |
| 8 | move a project as a package without keys | API | /api/project/export-package |
| 9 | project health indicator | UI | /api/project/health verdict with reasons, card on the plan page (Dec 4) |
| 10 | real time per phase | UI | /api/plan/timing from real events, card on the plan page (Dec 4) |
| 11 | idle-time improvement after approval | UI | app/idleimprove.go: off by default, propose + diff + impact report, approve per batch, backup and undo. Model stubbed in tests, no real run |
| 12 | simple-language learning mode | UI | app/simplemode.go, off by default |
| 13 | readable changelog per project | API | changelog.go /api/changelog |
| 14 | "try again with a clarification" | UI | /api/plan/retry reopens a failed item with the owner's note; button on failed plan rows (Dec 4) |
| 15 | custom roles | API | personas.go, teamroles.go |
| 16 | context inspector (what exactly was sent) | UI | /api/requests shows the full request and response per call; 🔍 مفتش السياق in the chat (Dec 4) |
| 17 | GitHub repo import | API | githubsync.go /api/github/import |
| 18 | compare two projects | UI | /api/runs/compare numbers + summary, card on the plan page (Dec 4) |
| 19 | ready project templates | API | templates.go (C11 skeletons) |
| 20 | import a folder from the machine as a project | UI | /api/projects/import-folder under the access roots; button in the chat (Dec 4) |
| 21 | kanban board for the plan | UI | read-only kanban of /api/ledger on the plan page (Dec 4) |
| 22 | free project idea generator | UI | app/ideagen.go, explicit button, one call. Model stubbed in tests |
| 23 | light mobile web page | UI | /chat menu button fixed; checked in headless Chrome at 390px only, not a real phone |
| 24 | plugins you add yourself | UI | plugintools.go, mcpadd.go /api/mcp/add (page calls it) |
| 25 | parallel projects with fair share | API | parallelprojects.go /api/parallel/* |
| 26 | priorities between projects | API | priorities.go /api/priority/* |
| 27 | usage prediction before a task | API | /api/plan/estimate, /api/d/cost-estimate |
| 28 | satisfaction rating after a task | UI | app/ratings.go, local only |
| 29 | productivity dashboard over time | UI | /api/usage/history bars for the last 14 days on the home page (Dec 4) |
| 30 | instant Arabic/English translation | UI | /api/translate one explicit model call per click; 🌐 per message (Dec 4) |

## Group 2: UI

| # | item | state | evidence / what is missing |
|---|------|-------|----------------------------|
| 1 | Ctrl+K command palette | UI | palOpen/PAL_CMDS in index.html, arrows/Enter/Esc (Dec 4) |
| 2 | shortcuts screen | UI | shortcuts.go /api/d/shortcuts; settings card lists and edits them (Dec 4) |
| 3 | tray icon | UI | Windows: real icon + Ctrl+Alt+Z by direct user32/shell32 calls (app/trayhost_windows.go), opt-in; Linux says not available. Code-only until run on Windows (Dec 4) |
| 4 | start with Windows | API | autostart.go /api/autostart |
| 5 | global hotkey quick question | UI (Windows code-only) | in-page Ctrl+J box; global Ctrl+Alt+Q on Windows via RegisterHotKey, not run on Windows |
| 6 | paste an error, get it explained in Arabic | UI | errexplain.go, /api/clipboard/analyze; card on the errors page (Dec 4) |
| 7 | copy button on code | UI | md2 wraps every code block with an انسخ button (Dec 4) |
| 8 | token counter under the input box | UI | /api/context/meter called on typing, shown under the chat input (Dec 4) |
| 9 | PDF export | UI | /api/export/pdf (page calls it) |
| 10 | bulk key import | API | bulkadd.go /api/accounts/bulk |
| 11 | tags and colours on accounts | UI | /api/accounts/meta; colour dot and tags in the accounts table (Dec 4) |
| 12 | note on each account | UI | /api/accounts/meta note field, shown under the tags (Dec 4) |
| 13 | clone a project | UI | /api/project/clone copies the tree and the plan with its status (Dec 4) |
| 14 | Arabic/English UI switch | API | langtoggle.go /api/d/lang |
| 15 | font size | UI | the page reads /api/uiprefs on load and applies it; slider in settings (Dec 4) |
| 16 | always-on-top mini window | UI (Windows code-only) | SetWindowPos on Windows, honest error on Linux; not run on Windows |
| 17 | search in the provider list | UI | provq filter input over the providers table (Dec 4) |
| 18 | backup to a flash drive | UI | /api/backup/drive zips to the chosen drive path; card in settings (Dec 4) |
| 19 | quick idea box | UI | /api/ideas global box, card on the home page (Dec 4) |
| 20 | optional alert sounds | UI | toggles in settings; the run page plays a WebAudio tone on done/error (Dec 4) |
| 21 | "what you are missing" on the home page | UI | /api/whats-missing computed from live state; d_miss card on the home page (Dec 4) |
| 22 | QR for the status page | UI | in-page JS QR generator (no dependency), settings card shows the /chat link when LAN access is on; generator decoded by an independent script, not by a phone camera (Dec 4) |
| 23 | usage charts | UI | stacked per-provider bars + legend + avg ms; screenshot-checked on seeded logs, not real usage |
| 24 | edit a message and resend | UI | /api/chat/edit on the project chat (snapshot kept); ✏️ on your messages (Dec 4) |
| 25 | pin important messages | UI | pins.go /api/pins; 📌 per message and a pinned panel in the chat (Dec 4) |
| 26 | remember window size and place | UI | /api/uiprefs stores win_w/h/x/y; the page reapplies them on load (browser may ignore resizeTo in a tab, noted in Settings) (Dec 4) |
| 27 | enable/disable accounts in bulk | UI | /api/accounts/toggle-bulk one request one save; checkboxes + bulk buttons (Dec 4) |
| 28 | webhook when work finishes | UI | /api/webhook/done POSTs project+event+time on run finish; settings card (Dec 4) |
| 29 | rename a project | UI | /api/project/rename moves the folder and every keyed record (Dec 4) |
| 30 | open the last project automatically | UI | /api/lastproject remembers on the machine; loadPL restores it (Dec 4) |

## Count

Group 1: 11 API, 14 UI, 1 PARTIAL, 4 NOT BUILT. Group 2: 3 API, 24 UI, 3 PARTIAL, 0 NOT BUILT. Total 60: API 14, UI 46, PARTIAL 0, NOT BUILT 0 (UI includes 2 Windows code-only items and the 390px headless-only mobile check).

Update Dec 4 (group A of the parent's build order): 8 group-2 items moved to UI: shortcuts screen, paste-an-error,
copy button, token counter, font size, alert sounds, edit-and-resend, pins. Pages verified by content tests, not by
running them in a browser.
Update Dec 4 (group B): folder import, kanban (read-only), project rename, open-last-project moved to UI.
Update Dec 4 (group 3 of the parent's order): Ctrl+K palette, provider search, bulk account toggle, tags/colours/note
per account, project clone, window size memory, "what you are missing" moved to UI (8 items; window size depends on
the browser allowing resizeTo, noted in Settings).
Update Dec 4 (group 4 of the parent's order): money value, project health verdict, real time per phase, context
inspector, compare two projects, usage dashboard over time moved to UI (6 items; dashboards render from the existing
real APIs, no invented numbers).
Update Dec 4 (group 5 of the parent's order): cross-project file search, branch a chat, retry with clarification,
instant translation, read aloud (browser speech), webhook on finish, backup to a drive, quick idea box moved to UI
(8 items); then QR and the Windows tray + hotkey (always-on-top still open). Still open: always-on-top,
satisfaction rating, idea generator, simple-language mode, idle-time improvement.
