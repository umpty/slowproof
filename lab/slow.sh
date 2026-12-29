#!/usr/bin/env bash
# A line with little upload (16 down, 1 up): other upload during the download test must be set aside, a quiet run must count.
set -euo pipefail
source "$(dirname "$0")/common.sh"

docker exec "$client" mkdir -p /data
for kind in quiet steady bursts; do
  shape 16 1
  now=2027-03-01T00:00:00Z
  lab -e LAB_DB=/data/slow-"$kind".db -e LAB_CMD=slow -e LAB_NOW="$now" -e LAB_KIND="$kind" | grep -E "^$kind:"
done
