#!/bin/sh
# Run from any directory. Build outside the installed copy, without invoking npm.
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=0 GOOS=darwin GOARCH=arm64
version=$(awk -F '"' '/^  "version":/ {print $4; exit}' ../packages/desktop/package.json)
case "$version" in ''|*[!0-9.]*) printf '%s\n' 'Invalid desktop version' >&2; exit 1 ;; esac
mkdir -p dist
stage=$(mktemp -d dist/build.XXXXXXXX)
trap 'rm -rf "$stage"' EXIT
bundle="$stage/SuperIU Projects.app"
resources="$bundle/Contents/Resources"
mkdir -p "$bundle/Contents/MacOS" "$resources/Licenses"
go build -trimpath -tags mygo_noinspector -ldflags='-s -w' -o "$bundle/Contents/MacOS/superiu-projects" ./cmd/projects
sed "s/@VERSION@/$version/g" packaging/Info.plist > "$bundle/Contents/Info.plist"
cp ../packages/desktop/assets/icon.icns "$resources/icon.icns"
cp ../LICENSE "$resources/Licenses/SuperIU.txt"
go list -tags mygo_noinspector -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Dir}}{{end}}{{end}}' ./cmd/projects > "$stage/dependencies"
sort -u "$stage/dependencies" | while IFS= read -r dir; do
    [ -n "$dir" ] || continue
    cp "$dir/LICENSE" "$resources/Licenses/$(basename "$dir").txt"
done
if [ "$(uname -s)" = Darwin ]; then
    codesign --force --sign - "$bundle"
    codesign --verify --strict "$bundle"
fi
tar -C "$stage" -czf "$stage/SuperIU-Projects-mac-arm64.tar.gz" 'SuperIU Projects.app'
mv "$stage/SuperIU-Projects-mac-arm64.tar.gz" dist/
printf '%s\n' "$PWD/dist/SuperIU-Projects-mac-arm64.tar.gz"
