#!/usr/bin/env bash
# Drive one memory-modes trial run through the shared driver: run.sh [--check] <arm> <slot 0-99> <full model id>.
set -euo pipefail
if [[ ${1:-} == --check ]]; then shift; set -- --check memory-modes "$@"; else set -- memory-modes "$@"; fi
exec "$(dirname "$0")/../lib/run.sh" "$@"
