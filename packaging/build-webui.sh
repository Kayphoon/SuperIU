#!/bin/sh
# Build the SuperIU WebUI frontend into internal/webui/dist/ and the desktop
# shell binary bin/superiu-web.
set -eu
cd "$(dirname "$0")/.."
if ! command -v go >/dev/null 2>&1 && [ -x /usr/local/go/bin/go ]; then
  PATH="/usr/local/go/bin:$PATH"
  export PATH
fi
if [ ! -d web/node_modules ]; then
  (cd web && npm install --no-audit --no-fund)
fi
node web/build.mjs
mkdir -p bin
go build -o bin/superiu-web ./cmd/webui
printf '%s\n' "built bin/superiu-web"
