#!/usr/bin/env bash
# The portal is sold to several firms, so no firm's name may be in the code that is shipped: the name,
# logos and colours come from Settings. Fails when one is found. Runs in CI on every change.
set -euo pipefail
cd "$(dirname "$0")/.."
if git grep -niE 'golden[ _-]?oak' -- backend frontend deploy docs/api 'docker-compose*.yml'; then
  echo "A firm's name is in the shipped code (above). It belongs in Settings, Firm." >&2
  exit 1
fi
echo "No firm's name in the shipped code."
