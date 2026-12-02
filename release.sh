#!/bin/sh
# usage: ./release.sh 0.11.0 owner/repo
#   -> builds dist/Zaynox-windows-amd64.zip and dist/Zaynox-linux-amd64.zip
#      plus one .sha256 each.
set -e
V=$1; R=$2
cd "$(dirname "$0")/src"
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X companyapp/app.Version=$V -X companyapp/app.DefaultRepo=$R" -o /tmp/Zaynox.exe ./cmd/zaynox
GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X companyapp/app.Version=$V -X companyapp/app.DefaultRepo=$R" -o /tmp/Zaynox ./cmd/zaynox
mkdir -p ../dist && rm -f ../dist/*
cd /tmp
zip -q "$OLDPWD/../dist/Zaynox-windows-amd64.zip" Zaynox.exe
zip -q "$OLDPWD/../dist/Zaynox-linux-amd64.zip" Zaynox
cd "$OLDPWD/../dist"
# Zaynox-* only since 0.12.3: Mo's install migrated off the CompanyApp name (confirmed).
for z in Zaynox-windows-amd64.zip Zaynox-linux-amd64.zip; do
  sha256sum "$z" | cut -d' ' -f1 > "$z.sha256"
done
ls -la .
