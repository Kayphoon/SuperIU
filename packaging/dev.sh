#!/bin/sh
# Run on dev as the user who owns the project directories and the installed hc.
# Pass the path of a superiud downloaded from GitHub Actions to skip the build.
set -eu
umask 077
prebuilt=${1:-}
[ -z "$prebuilt" ] || prebuilt=$(realpath -- "$prebuilt")
cd "$(dirname "$0")/.."
[ "$(uname -s)" = Linux ]
[ -x "$HOME/.local/bin/hc" ]
unit=superiu-next.service
bin=$HOME/.local/bin/superiud
service=$HOME/.config/systemd/user/$unit
state=$HOME/.local/share/superiu-next
mkdir -p "${service%/*}" "$state"
[ ! -L "$state" ] && [ "$(stat -c '%a:%u' "$state")" = "700:$(id -u)" ] || exit 1
for path in "$service" "$bin" "$state/hc.key"; do
    if [ -L "$path" ]; then printf 'Refusing symlink %s\n' "$path" >&2; exit 1; fi
done
stage=$(mktemp -d "$state/.install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
if [ -n "$prebuilt" ]; then
    install -m 700 "$prebuilt" "$stage/superiud"
else
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$stage/superiud" ./cmd/superiud
fi
if [ ! -e "$state/hc.key" ]; then
    if [ -e "$state/projects.json" ]; then printf 'Restore the original hc.key before updating.\n' >&2; exit 1; fi
    head -c 32 /dev/urandom > "$stage/hc.key"
    ln "$stage/hc.key" "$state/hc.key"
fi
[ "$(stat -c '%a:%u:%s' "$state/hc.key")" = "600:$(id -u):32" ] || exit 1
if [ -f "$bin" ] || [ -f "$service" ]; then
    backup=$(mktemp -d "$state/previous.XXXXXXXX")
    if [ -f "$bin" ]; then cp -p "$bin" "$backup/"; fi
    if [ -f "$service" ]; then cp -p "$service" "$backup/"; fi
    printf 'Previous version saved to %s\n' "$backup"
fi
install -m 700 "$stage/superiud" "$stage/bin"
mv -f "$stage/bin" "$bin"
install -m 600 "packaging/$unit" "$stage/unit"
mv -f "$stage/unit" "$service"
systemctl --user daemon-reload
systemctl --user enable "$unit"
systemctl --user restart "$unit"
for n in 1 2 3 4 5; do
    if printf '%s\n' '{"Op":"snapshot"}' | "$bin" rpc >/dev/null 2>&1; then
        systemctl --user is-active "$unit"
        exit 0
    fi
    sleep 1
done
printf 'No snapshot response, check systemctl --user status %s\n' "$unit" >&2
exit 1
