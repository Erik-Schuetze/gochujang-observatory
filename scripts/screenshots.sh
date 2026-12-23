#!/usr/bin/env bash
# Capture the observatory in light/dark desktop and mobile. Requires chromium.
set -euo pipefail
BASE="${1:-http://127.0.0.1:8090}"
OUT="${2:-screenshots}"
mkdir -p "$OUT"
CHROME="${CHROME:-chromium}"
pages=(
  "home:/:1440,1800"
  "home-dark:/?theme=dark:1440,1800"
  "sessions:/sessions:1440,2200"
  "notes:/notes:1440,2200"
  "questions:/questions:1440,2600"
  "question:/questions/Q-34b113faab99b166:1440,2600"
  "observations:/observations:1440,2600"
  "artifacts:/artifacts:1440,1600"
  "archive:/archive:1440,1600"
  "status:/status:1440,1800"
  "mobile:/:390,1400"
  "mobile-dark:/?theme=dark:390,1400"
  "mobile-sessions:/sessions:390,1400"
)
for spec in "${pages[@]}"; do
  IFS=: read -r name path size <<<"$spec"
  "$CHROME" --headless=new --no-sandbox --disable-gpu --hide-scrollbars \
    --virtual-time-budget=1800 --screenshot="$OUT/$name.png" \
    --window-size="$size" "$BASE$path" >/dev/null 2>&1
  echo "$OUT/$name.png"
done
