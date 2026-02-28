#!/bin/bash
# prospect-daily.sh — Daily automation for prospect pipeline.
# Iterates all active targets sorted by least recently crawled.
# Run via crontab, GKE CronJob, or GitHub Actions.
#
# Usage:
#   ./scripts/prospect-daily.sh                     # default (10 leads/target)
#   MAX_PER_TARGET=20 SECTOR=finance ./scripts/prospect-daily.sh

set -euo pipefail

MAX_PER_TARGET="${MAX_PER_TARGET:-10}"
SECTOR="${SECTOR:-}"
LOG_DIR="${LOG_DIR:-$HOME/prospect-reports}"

mkdir -p "$LOG_DIR"
LOG_FILE="$LOG_DIR/daily-$(date +%Y-%m-%d).log"

echo "=== Prospect Daily Pipeline $(date -Iseconds) ===" | tee -a "$LOG_FILE"
echo "Max per target: $MAX_PER_TARGET  Sector: ${SECTOR:-all}" | tee -a "$LOG_FILE"
echo | tee -a "$LOG_FILE"

ARGS="--max-per-target=$MAX_PER_TARGET"
if [ -n "$SECTOR" ]; then
  ARGS="$ARGS --sector=$SECTOR"
fi

haiphen prospect run-all $ARGS \
  2>&1 | tee -a "$LOG_FILE"

echo | tee -a "$LOG_FILE"
echo "=== Pipeline complete $(date -Iseconds) ===" | tee -a "$LOG_FILE"
