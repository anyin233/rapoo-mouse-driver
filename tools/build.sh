#!/bin/sh
# Builds Rapoo Mouse Driver for Apple silicon and signs it ad hoc with a designated
# requirement of its bundle identifier alone.
#
# Why: mygo's ad-hoc signature requires the exact binary (its cdhash), and
# macOS keeps the Input Monitoring grant against that requirement, so every
# rebuild would lose the grant. Requiring only the identifier keeps it.
#
# Usage: tools/build.sh   (from anywhere; builds into build/darwin-arm64)
set -eu
cd "$(dirname "$0")/.."
GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform darwin/arm64 -skip-dmg
app="build/darwin-arm64/Rapoo Mouse Driver.app"
id=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")
codesign --force --sign - -r="designated => identifier \"$id\"" "$app"
codesign --verify --strict "$app"
codesign -d -r- "$app" 2>&1 | grep designated
