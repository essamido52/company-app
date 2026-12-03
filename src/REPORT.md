# Zaynox build — consolidated package

Built from the working tree at `/tmp/h25/w/src` (module `companyapp`, main package `./cmd/zaynox`).

## Test result

```
$ go test -count=1 ./app
ok  	companyapp/app	91.902s
```

Full suite green, run from the module directory, immediately before packaging.

## What changed since handoff47

11 files changed, 141 new, 0 removed. Full list in `changes.txt` inside this package.

### Search (English / Arabic / mixed / code identifiers)
- `app/semsearch.go` — Arabic normalisation (hamza, taa marbuta, alef maqsura, tashkeel, tatweel U+0640, Arabic-Indic digits U+0660-0669 and U+06F0-06F9, presentation forms U+FE70-U+FEFF, lam-alef ligature split, bidi/zero-width marks with a same-script rule); exact identifier matching (a typed symbol or file name ranks the file that holds it, exact case then case-insensitive); Arabic prefix matching with optional definite article.
- `app/search_norm_test.go`, `app/searchexact_test.go`, `app/search_prefix_test.go` — 12 tests.
- `app/chatsearch.go` — index cache keyed on a fingerprint of the session files (name, size, mtime) with a 5 minute ceiling; prefix matching with the same article rule as project search.
- `app/chatsearch_cache_test.go`, `app/chatsearch_prefix_test.go` — 8 tests.

### PDF
- `app/doctext_pdf.go` — ASCII85Decode, skipping embedded font programs and images, hex strings through the document's own ToUnicode CMaps, Arabic letter-order repair for documents written by our own writer.
- `app/pdflines.go` — line rebuilding by baseline y from Td / Tm, reading order inside a line, the space the stream does not carry.
- `app/doctext_pdf2_test.go`, `app/pdflines_test.go` — 10 tests.

### Company ladder
- `app/companyladder.go` — the structure from `company-app-design-decisions.md`: courier, builder team, reviewer team, per-team supervisor, general supervisor, maestro; an error is fixed at the lowest capable level and escalates one rung at a time; the model for a rung is the cheapest measured model that meets its strength; general and project rules ride along on every step.
- `app/engine.go` — the attempt loop now walks the ladder (the old attempt-number switch is gone), and each escalation emits an Arabic event.
- `app/companyladder_test.go`, `app/companyladder_engine_test.go` — 7 tests, one of which drives the real engine through a broken build and a failing test and reads the events table.

### Scorecard
- `app/endpointscan.go`, `app/scorecard.go` — when the source sits next to the binary the endpoint count comes from scanning the Go files (every `regAPI`, `mux.HandleFunc` and `mux.Handle` registration, deduplicated); when it does not, the old "minimum" label and note stay.
- `app/endpointscan_test.go` — 3 tests.

### Earlier in this release (already in handoff47 and before)
ToUnicode CMap in the PDF writer, team roles proven in the engine, lint gate, self-review, MCP add/delete UI, speed work on `/api/tools` and `/api/env`, zstd/sqlite justification, marketing channel limits, Rafeeq owner card and host guard, docs and score pages.

## Verified

- `go test -count=1 ./app` green (91.902s) — 60+ tests including every test listed above.
- Live on the running app (port 8795, `COMPANYAPP_HOME=/tmp/h25/homeC`):
  - `/api/doctext` on a real PDF exported by the app returns readable Arabic, in reading order, line by line.
  - `/api/scorecard` reports `endpoints: 302` with the label "من مسح السورس" (source scan over 188 Go files), instead of the old floor of 213.
  - `/api/search/chat` returns hits for "تسجي" and "التسجيل" (both 2 hits), and the status endpoint shows `index_cache {builds: 1, reuses: 5}`.
  - `/api/semsearch` returns hits for "الفات", "المشرو", "chatSearc", "semNorm".
- Recall measurement on the unit corpus for the Arabic folds: 5/7 (71%) before, 7/7 (100%) after.
- Live before/after measurement on the real corpus (app source + an Arabic document extracted from the app's own PDF): 9/9 top-10 hits and MRR 1.000 both before and after, so no regression; the run also caught a real regression in the invisible-mark rule which was fixed and covered by a test.

## Not verified

- No run with real provider models: every engine test uses the fake provider. The ladder, failover and gates have not been exercised against a paid/real endpoint here.
- Windows-only steps remain unproven: `.bat` swap execution, shell restart, rollback to `.prev`, real Windows asset download, sqlite/zstd numbers on Windows.
- PDF extraction of documents from other writers: no ToUnicode means no way to map glyphs; such a file extracts what its stream says.
- Mixed-direction lines in our own PDF: Arabic runs and their order are correct, but a line that mixes Latin and Arabic can still order the Latin segments the way the writer drew them ("- Zaynox تقرير drydemo" instead of "تقرير drydemo - Zaynox"). A full bidi reorder is not implemented.
- Instagram 2200 characters / 30 hashtags: still not confirmed from the Instagram reference page itself.
