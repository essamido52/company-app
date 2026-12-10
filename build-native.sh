#!/usr/bin/env bash
# The native bundle is Windows-only (PySide6 shell + Windows speech engine), so this is a
# thin wrapper, not a second recipe: it runs src/scripts/build-native-windows.ps1 through
# pwsh and refuses honestly when there is no PowerShell to run it with.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
# 155: نسخة البرنامج مطلوبة: بتتطبع جوه الحزمة (zaynox_buildver.py) وبتتختم على
# الباك-إند، وبها النافذة تعرف نسختها بدل ما تعتمد على ملف .zaynox-version.
if [ -z "${1:-}" ]; then
  echo "native build: version is required, e.g. build-native.sh native-win-155" >&2
  exit 1
fi
echo "native build: version=$1"
if ! command -v pwsh >/dev/null 2>&1; then
  echo "native bundle: needs Windows + PowerShell (pwsh). Build it on Windows with src/scripts/build-native-windows.ps1" >&2
  exit 1
fi
exec pwsh -NoProfile -File "$here/src/scripts/build-native-windows.ps1" "$@"
