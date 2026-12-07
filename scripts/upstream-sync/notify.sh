#!/usr/bin/env bash
# notify.sh "<text>"
# Default notifier: appends the text to <log dir>/status.log and prints
# "notify=local-only" as its last line. It sends nothing anywhere. Point
# --notify / AO_SYNC_NOTIFY at your own program to alert a person or channel.
set -u

text="${1:?usage: notify.sh <text>}"
LOG_DIR="${AO_SYNC_LOG_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/ao-upstream-sync}"
mkdir -p "$LOG_DIR"

printf '%s %s\n' "$(date +%FT%T)" "$text" >>"$LOG_DIR/status.log"
echo "notify=local-only"
