#!/usr/bin/env bash
# Measures how many bytes the interface counts for each byte of payload, on links that lose packets.
set -euo pipefail
source "$(dirname "$0")/common.sh"

for loss in 0 1 3 5 10; do
  for round in 1 2 3; do
    shape 100 100 "loss ${loss}%"
    echo "loss ${loss}% round ${round}: $(lab -e LAB_CMD=margin)"
  done
done
