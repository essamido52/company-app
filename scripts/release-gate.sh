#!/usr/bin/env bash
# Release gate. Runs the whole suite, the end-to-end checks against the real built
# binary and the fake provider, and the requirement matrix check. Any failing test,
# any unexpected skip, or any uncovered requirement makes it exit non-zero.
# The publisher must run this and must not publish when it fails (release.sh does).
#
#   scripts/release-gate.sh
#   RELEASE_GATE_E2E=a.json,b.json scripts/release-gate.sh   # also require other OS e2e results (CI does this)
set -uo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC="$HERE/../src"
OUT="${GATE_OUT:-$HERE/../gate-out}"
mkdir -p "$OUT"
cd "$SRC" || exit 2
EXE=zaynox; case "$(go env GOOS)" in windows) EXE=zaynox.exe;; esac
fail=0

echo "== vet";            go vet ./... || fail=1
echo "== go test (all)";  go test -count=1 -json ./... > "$OUT/go-test.json" 2> "$OUT/go-test.err"; [ $? -eq 0 ] || { echo "go test reported failures"; fail=1; }
echo "== build binary";   go build -o "$OUT/$EXE" ./cmd/zaynox || { echo "build failed"; exit 1; }
echo "== e2e (real binary + fake provider, no API key)"
go run ./cmd/e2e -bin "$OUT/$EXE" -out "$OUT/e2e-results.json" | tee "$OUT/e2e.txt"; [ "${PIPESTATUS[0]}" -eq 0 ] || fail=1
E2E="${RELEASE_GATE_E2E:-$OUT/e2e-results.json}"
echo "== matrix"
go run ./cmd/matrixcheck -gojson "$OUT/go-test.json" -e2e "$E2E" -tsv "$HERE/../docs/requirements.tsv" -out "$HERE/../docs/REQUIREMENTS-MATRIX.md" -app app | tee "$OUT/matrix.txt"; [ "${PIPESTATUS[0]}" -eq 0 ] || fail=1

if [ $fail -ne 0 ]; then echo "RELEASE GATE: FAILED, do not publish"; exit 1; fi
echo "RELEASE GATE: PASSED"
git -C "$HERE/.." rev-parse HEAD > "$OUT/GATE-PASSED" 2>/dev/null || date > "$OUT/GATE-PASSED"
