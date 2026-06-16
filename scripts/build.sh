#!/usr/bin/env bash
# Build FlowBoard's web binary. Guarded routes need the GOWDKGuardRegistry /
# GOWDKAuthProvider hooks compiled into the generated gowdkapp package, so we
# copy the hook file into the generated app dir before `gowdk build`.
set -euo pipefail

cd "$(dirname "$0")/.."

APP_HOOKS_DIR=".gowdk/site/gowdkapp"
mkdir -p "$APP_HOOKS_DIR"
cp apphooks/flowboard_hooks.go.txt "$APP_HOOKS_DIR/flowboard_hooks.go"

exec gowdk build "$@"
