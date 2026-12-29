#!/bin/sh
# Run from any directory. Build outside the installed copy, without invoking npm.
# With MYGO_UPDATER_PRIVATE_KEY set, as a release has it, the app updates itself
# from this repository's releases and the signed update files land in dist/.
set -eu
cd "$(dirname "$0")/.."
version=${SUPERIU_VERSION:-$(awk -F '"' '/^  "version":/ {print $4; exit}' packages/desktop/package.json)}
case "$version" in ''|*[!0-9.]*) printf '%s\n' 'Invalid desktop version' >&2; exit 1 ;; esac
if [ -e mygo.json ]; then printf '%s\n' 'Remove mygo.json: this script writes its own.' >&2; exit 1; fi
public=
if [ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
    public=$(go run ./cmd/superiu-release public)
fi
mygo=github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
mkdir -p dist
stage=$(mktemp -d "$PWD/dist/build.XXXXXXXX")
trap 'rm -rf "$stage" mygo.json' EXIT

mkdir "$stage/Licenses"
cp LICENSE "$stage/Licenses/SuperIU.txt"
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go list -tags mygo_noinspector -deps \
    -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Dir}}{{end}}{{end}}' ./cmd/projects > "$stage/dependencies"
sort -u "$stage/dependencies" | while IFS= read -r dir; do
    [ -n "$dir" ] || continue
    cp "$dir/LICENSE" "$stage/Licenses/$(basename "$dir").txt"
done

updates=
if [ -n "$public" ]; then
    # Deltas start from published releases, which a rehearsal's key did not sign.
    deltas=${SUPERIU_DELTAS:-3}
    updates="\"updates\": {\"github\": \"kayphoon/superiu\", \"publicKey\": \"$public\", \"deltas\": $deltas},"
fi
cat > mygo.json <<JSON
{
  "name": "SuperIU Projects",
  "slug": "superiu-projects",
  "identifier": "com.superiu.projects",
  "license": "MIT",
  "version": "$version",
  "main": "./cmd/projects",
  "resources": ["dist/$(basename "$stage")/Licenses"],
  $updates
  "macos": {
    "icon": "packages/desktop/assets/icon.icns",
    "infoPlist": {
      "CFBundleDevelopmentRegion": "zh_CN",
      "NSRequiresAquaSystemAppearance": false
    }
  }
}
JSON
CGO_ENABLED=0 go run "$mygo" build -platform darwin/arm64 -skip-dmg -o "$stage/out"

bundle=$(find "$stage/out" -type d -name 'SuperIU Projects.app' -prune | head -n 1)
[ -n "$bundle" ]
if [ "$(uname -s)" = Darwin ]; then
    codesign --verify --strict "$bundle"
fi
tar -C "$(dirname "$bundle")" -czf "$stage/SuperIU-Projects-mac-arm64.tar.gz" 'SuperIU Projects.app'
mv "$stage/SuperIU-Projects-mac-arm64.tar.gz" dist/
if [ -n "$public" ]; then
    out=$(dirname "$bundle")
    mv "$out/update-darwin-arm64.json" "$out/superiu-projects-$version-darwin-arm64.tar.gz" "$out/install.sh" dist/
    find "$out" -maxdepth 1 -name '*.delta' -exec mv {} dist/ \;
fi
printf '%s\n' "$PWD/dist/SuperIU-Projects-mac-arm64.tar.gz"
