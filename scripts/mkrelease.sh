#!/usr/bin/env bash
# Builds the release assets an INSTALLED Zaynox build can self-update from.
# usage: scripts/mkrelease.sh <semver, e.g. 0.12.5> [outdir]
#
# What the installed updater reads (app/update.go, checkUpdateNet):
#   1. github.com/<repo>/releases/latest  -> the newest STABLE release (pre-releases and drafts are never returned)
#   2. its tag must be semver (vX.Y.Z) and higher than the running build's Version
#   3. assets Zaynox-<os>-amd64.zip and Zaynox-<os>-amd64.zip.sha256 (bare 64-hex digest)
#   4. the exe inside the zip must be named Zaynox.exe / Zaynox, and must carry the SAME version as the tag,
#      otherwise the new build would offer the same update again.
# So publish with:   gh release create v<semver> <outdir>/* --title ... --latest      (NOT --prerelease)
set -euo pipefail
VER="${1:?usage: mkrelease.sh <semver> [outdir]}"
OUT="$(realpath -m "${2:-dist}")"
[[ "$VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "version must look like 0.12.5 (no v prefix, no suffix): the updater compares X.Y.Z only" >&2; exit 2; }
cd "$(dirname "$0")/.."
rm -rf "$OUT"; mkdir -p "$OUT"
LD="-s -w -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.Version=$VER"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$LD -H windowsgui" -o "$tmp/Zaynox.exe" ./cmd/zaynox
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$LD" -o "$tmp/Zaynox" ./cmd/zaynox
( cd "$tmp" && zip -q "$OUT/Zaynox-windows-amd64.zip" Zaynox.exe && zip -q "$OUT/Zaynox-linux-amd64.zip" Zaynox )
cp "$tmp/Zaynox" "$OUT/zaynox-linux-amd64"
for f in "$OUT"/Zaynox-*.zip "$OUT"/zaynox-linux-amd64; do
  sha256sum "$f" | cut -d' ' -f1 > "$f.sha256"   # bare digest + newline: what the updater parses
done
( cd "$OUT" && sha256sum Zaynox-*.zip zaynox-linux-amd64 > SHA256SUMS.txt )
# self-check: the stamped version really is inside both binaries
grep -aq "$VER" "$tmp/Zaynox.exe" && grep -aq "$VER" "$tmp/Zaynox" || { echo "version $VER is not stamped in the binaries" >&2; exit 1; }
ls -l "$OUT"; echo "OK: publish as a STABLE release tagged v$VER (gh release create v$VER $OUT/* --latest)"
