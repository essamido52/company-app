# Zaynox build — consolidated package

Built from the working tree at `/tmp/h25/w/src` (module `companyapp`, main package `./cmd/zaynox`).

## Test result

```
$ go test -count=1 ./app
ok  	companyapp/app	95.881s
```

Full suite green, run from the module directory, immediately before packaging.

## The six audit findings, in the order they were fixed

### 1. The company ladder is wired, and every level has its own model
- `app/companyladder.go` — `ladderBand(level)` gives each of the six levels its own band
  (maestro 1-1, general-supervisor 2-2, team-supervisor 3-3, reviewer 4-6, builder 7-12,
  courier 13-huge), `ladderStep` returns `auto-band:<lo>:<hi>`, and `ladderNextLevel` picks
  the rung from the error kind: a failing test jumps straight to the rung that fixes tests,
  anything else climbs one level at a time.
- `app/router.go` — `bandCandidates` orders a band by measured benchmark score, then real-run
  quality, then tier. An unmeasured model sorts after every measured one; a band past the end
  falls back to the weakest band, never the strongest.
- `app/engine.go` — the attempt loop walks the ladder; the architect override applies to
  attempt 1 only.
- Tests: `TestLadderBandsAreDistinct`, `TestLadderStepGivesEachLevelItsOwnModel` (12 measured
  models, 6 distinct picks), `TestEngineWalksTheLadderOnRepeatedFailures` (real engine: a broken
  build stays with builder, a failing test escalates to reviewer).

### 2. PDF text from another program, and word order inside a line
- `app/doctext_pdf.go` — `bfrange` in a ToUnicode CMap is `<lo> <hi> <destStart>` and the
  destination counts up with the code; we used to read only the first value, which is why
  Chrome's "123" came out "505". `pdfArabicForms` folds every Arabic presentation form back to
  its base letter, and the lam-alef ligature becomes two letters.
- `app/pdflines.go` — reading order is rebuilt from the x position of every drawn run, never
  from the order it appears in the stream: a line that reads right to left has its words
  reversed while each number keeps its digits, gaps come from the drawn x distances (a writer
  that draws one glyph per run leaves no space characters at all), and a line is reversed only
  when its Arabic was drawn as shaped glyphs, so a writer that stores base letters in reading
  order is left alone.
- Verified against a real Chrome PDF (`/tmp/h25/chrome-ar.pdf`, printed by headless Chrome):
  "الفاتورة رقم 123 بتاريخ 2026-12-03", "Total amount: 1,250.75 EGP",
  "مرحبا بك في زينوكس، هذا سطر عربي طويل للاختبار".
- Verified against our own exported PDF (`/tmp/h25/live-report.pdf`): "التاريخ 03-12-2026: 23:14",
  "1. اعمل ملف js.new/src فيه دالة جمع", "المشروع drydemo:".
- Tests: `TestPDFRangeDestinationCountsUp`, `TestPDFPresentationFormsBecomeLetters`,
  `TestPDFReverseArabicRun`, `TestPDFReadingOrderMixedLine`, `TestPDFReadingOrderKeepsNumbersIntact`.

### 3. The endpoint source-scan count works in the shipped layout
- `app/routes_manifest.txt` (302 routes) is generated from source and embedded with `//go:embed`
  in `app/endpointscan.go`. `endpointCount` goes: source scan (source next to the binary) →
  embedded manifest (only when `registered*2 >= len(list)`, so a small test mux keeps its own
  count) → the honest minimum label.
- Tests: `TestRoutesManifestMatchesSource` (fails on drift), `TestManifestRoutesReadable`,
  `TestEndpointCountUsesManifestWhenNoSource`, `TestEndpointCountFallsBackToMinimum`.

### 4. Arabic search: و/ب/ل prefixes and ؤ/ئ folding
- `app/semsearch.go` — `semNormRune` folds ؤ→و and ئ→ي; `semArticleForms` handles و/ب/ل and
  their combinations with ال in both directions over two passes (ل+ال = لل), minimum 3 runes,
  shared by project and chat search.
- Tests: `TestSemArabicPrepositionsFindWord`, `TestSemHamzaOnWawAndYaaFolds`.

### 5. Router failover: the two agreed rules, no silent downgrade, an honest stop message
- `app/router.go` — one explicit order, provider then account then the strongest model of that
  account. What separates the two rules is the scope of the cooldown: a per-model limit cools
  that model only, so the next attempt is the next model on the same account; a per-account
  limit cools the whole account, so the next attempt is the next account, then the next
  provider. Before this the model rank dominated the key and jumped to another account first.
- The silent downgrade is gone: the `auto-strong` → `auto` fallback is removed, and tier 3 is no
  longer accepted by `auto` or `auto-strong` (`auto-build` keeps the medium band on purpose).
  When nothing meets the capability the candidate list stays empty.
- The stop message names the missing capability in Arabic ("مفيش موديل قوي للمهمة دي متاح
  دلوقتي...") instead of telling the owner to add an account.
- `app/archsplit.go` now takes the editor from the cheapest strong model, not tier 3.
- Tests: `TestPerAccountOrderExhaustsThisAccountFirst`,
  `TestPerModelOrderPrefersNextModelOnSameAccount`, `TestNoDowngradeForStrongRequests`,
  `TestStopMessageNamesTheMissingCapability`, `TestCoolUntilFollowsTheLimitScope`.
- Verified on a running app: `POST /v1/chat/completions` with `model: auto-strong` and only a
  medium model configured answers 503 with the capability message above.

### 6. Quota counting includes streaming requests
- `app/router.go` — `copyFlushTokens` passes the stream through unchanged and watches the last
  64KB for the usage object a provider reports; `app/quota.go` gains `quotaTokensFromStream` and
  `quotaTokensFromUsageObj`. Request counting already covered streams; token counting did not.
- Tests: `TestQuotaCountsStreamingRequests` (one request, 45 tokens from the usage chunk, then
  429 when the budget is spent), `TestQuotaStreamWithoutUsageStillCountsTheRequest`.

## Verified vs not tested

Verified by a real run:
- Full test suite green (93.143s).
- Chrome-produced PDF extraction, both the digits and the Arabic reading order.
- Our own exported PDF reading order.
- The failover stop message on the running app.

Not tested here:
- Anything that needs a real Windows machine or the native PySide6 shell.
- The streaming quota against a real provider (only against a local upstream in the tests and
  through the real proxy handler).
- A PDF from Word or Acrobat: only Chrome and our own writer were checked.

## The red-team findings against aa912b5

Each one is fixed and covered by a test that fails on the old build.

1. A scanned .json with `mcpServers` ran its command at startup. `app/mcp.go` now keeps an
   owner consent list (`data/mcp-enabled.json`); a discovered server is listed with
   `needs_consent` and never started. Test: `TestScannedMCPConfigIsNotExecuted`.
2. /v1 accepted any Origin and Host. `app/gatewayauth.go` `secure` now runs the host and origin
   check on every route, /v1 included, and honours `COMPANYAPP_ALLOW_LAN`.
   Test: `TestV1RejectsForeignHostAndOrigin`, `TestGatewayKeyGuardsRemoteClientsOnly`.
3. Adding an account fired ~224 benchmark requests. `maybeBench` is gone: the benchmark starts
   only from POST /api/bench. Test: `TestBenchmarkNeverStartsByItself`.
4. The quota was skipped without an `X-Project` header. No header now means the `default`
   project, a name with no rule falls under the default rule, and /v1/embeddings is gated too.
   Tests: `TestQuotaAppliesWithoutProjectHeader`, `TestEmbeddingsRespectQuota`.
5. `POST /api/update/check` accepted a `repo` and moved the update source. The source is pinned:
   the API refuses a different repo and a hand-edited config cannot move it.
   Test: `TestUpdateSourceIsPinned`.
6. diff/apply could write `.git/config`. `scSafeRel` refuses `.git`, `.hg` and `.svn`.
   Test: `TestDiffCannotWriteGitConfig`.
7. `/api/mcp/add` ran the command at once. It saves and returns a hint unless the body carries
   `confirm: true`; `/api/mcp/enable` is the owner's switch. Tests: `TestMCPAddNeedsConfirmationToRun`,
   `TestMCPAddAndDeleteFromInterface`.
8. `/api/doctext` read any path. It is limited to the app folder, the home folder and temp, and
   refuses key folders and secret file names. Test: `TestDocTextPathGuard`.
9. import-zip advertised 200MB but the body limit was 1MB. The endpoint reads up to the
   advertised size. Test: `TestZipImportAcceptsLargeBody`.
10. A 200 that is not JSON counted as success, and a 401 or a 500 was reported as a limit.
    The proxy peeks the body, and the stop message names the real reason with type
    `all_attempts_failed`. Tests: `TestNonJSON200IsNotSuccess`, `TestExhaustedMessageNamesTheRealReason`.
11. The update path guard used `HasPrefix`, so `../Zaynox.new-evil/x` escaped staging. It now
    compares `filepath.Rel`. Test: `TestUpdateZipEntryCannotEscape`.
12. The secret list missed `id_ecdsa`, `credentials`, `.npmrc` and `.keystore`.
    Test: `TestSecretNamesCoverRealCredentialFiles`.
13. `ladderStep` fell back to `auto` when a rung had no model, which switched the ladder off.
    It now widens to the nearest rung with a model, only towards stronger models, and otherwise
    returns the exact band so the stop message names the missing capability.
    Test: `TestLadderNeverFallsBackToAuto`.

No new feature, screen or setting was added for any of this.
