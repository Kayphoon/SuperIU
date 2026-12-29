#!/bin/sh
# Builds and signs everything one release publishes into dist/, and checks it
# as an installed copy will. Needs MYGO_UPDATER_PRIVATE_KEY. Publishes nothing.
set -eu
cd "$(dirname "$0")/.."
if [ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
    printf '%s\n' 'MYGO_UPDATER_PRIVATE_KEY is not set: create a key with "mygo keygen" and add mygo-update.key to the repository secrets.' >&2
    exit 1
fi
version=$(awk -F '"' '/^  "version":/ {print $4; exit}' packages/desktop/package.json)
rm -rf dist
sh packaging/macos.sh
public=$(go run ./cmd/superiu-release public)
flags="-s -w -X github.com/Kayphoon/SuperIU/internal/release.Version=$version -X github.com/Kayphoon/SuperIU/internal/release.PublicKey=$public"
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="$flags" -o "dist/superiud-linux-$arch" ./cmd/superiud
done
cp packaging/superiu-next.service dist/
go run ./cmd/superiu-release manifest -version "$version" -dir dist
go run ./cmd/superiu-release verify -version "$version" -dir dist
# install.sh checks what it downloads against this list.
(cd dist && find . -maxdepth 1 -type f ! -name SHA256SUMS | sed 's|^\./||' | LC_ALL=C sort | xargs shasum -a 256 > SHA256SUMS)
cat dist/SHA256SUMS
