#!/usr/bin/env bash
set -euo pipefail

CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."

npm ci
npm run build:packages
node scripts/report-frontend-compiler.mjs
npm run build --workspace web
python3 scripts/verify-frontend-dist.py web/dist
