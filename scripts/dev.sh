#!/usr/bin/env bash
# Runs FiveLeaf Dev with live reload (go tool mygo dev) beside the everyday
# FiveLeaf. MyGo gives it the identifier dev.fiveleaf.editor.dev, so its own
# instance lock and window state. Custom data folders skip settings import.
# Usage: scripts/dev.sh
# FIVELEAF_DATA_DIR picks another data folder (default: FiveLeaf-dev beside FiveLeaf's).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
if [[ -z ${FIVELEAF_DATA_DIR:-} ]]; then
  local_settings="$HOME/Library/Application Support/FiveLeaf/settings.json"
  FIVELEAF_DATA_DIR="$HOME/Library/Application Support/FiveLeaf-dev"
  if [[ -f "$local_settings" ]]; then
    mkdir -p "$FIVELEAF_DATA_DIR"
    dev_settings="$FIVELEAF_DATA_DIR/settings.json"
    if [[ -f "$dev_settings" && ! -e "$dev_settings.before-import" ]]; then
      cp -p "$dev_settings" "$dev_settings.before-import"
    fi
    temporary_settings=$(mktemp "$dev_settings.XXXXXX")
    cat "$local_settings" > "$temporary_settings"
    mv -f "$temporary_settings" "$dev_settings"
  fi
fi
export FIVELEAF_DATA_DIR

# MyGo creates its own data folder, but not one set with SetPath.
mkdir -p "$FIVELEAF_DATA_DIR"

echo "==> mygo dev (data in $FIVELEAF_DATA_DIR)"
cd "$ROOT"
if [[ "${FIVELEAF_AGENTS:-1}" == 1 ]]; then
  export GOFLAGS="${GOFLAGS:-$(go env GOFLAGS)} -tags=fiveleaf_agents"
fi
exec go tool mygo dev
