#!/usr/bin/env bash
set -euo pipefail

go list ./... | awk 'NF && $0 !~ /node_modules/'
