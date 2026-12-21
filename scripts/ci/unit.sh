#!/usr/bin/env bash
# Portable unit quality contract (Phase 17).
# Same checks as CI / unit (minus runner setup). Requires: go; Node 22+ on PATH
# for TestCacheAdminUI_Node (node --test).
#
# Usage:
#   bash scripts/ci/unit.sh
#   make check
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "${ROOT}"

export GOFLAGS="${GOFLAGS:--mod=readonly}"

echo "==> go mod verify"
go mod verify

echo "==> gofmt"
# Tracked files only: untracked trees (e.g. local worktrees) are not this repo's code.
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  files="$(git ls-files -z -- '*.go' | xargs -0 -r gofmt -l)"
else
  files="$(gofmt -l .)"
fi
if [[ -n "${files}" ]]; then
  echo "gofmt needed on:" >&2
  echo "${files}" >&2
  exit 1
fi

echo "==> go vet"
go vet ./...

echo "==> go test ./..."
go test ./...

# Concurrent ClaimGuestCart + extension fakes (PR-1581): catch map races that
# can fatal the package without a --- FAIL line under plain go test.
echo "==> go test -race ./internal/application/cart/"
go test -race ./internal/application/cart/

# Phase 17 portable-script / product-init regressions (present on Shopanda trees).
# Do NOT auto-set SHOPANDA_PLATFORM here — product clones keep the promote fixture
# and must be able to scaffold plugins without reserved-slugs covering them.
# Live upstream CI sets SHOPANDA_PLATFORM=1 on the unit job only.
if [[ -f "${ROOT}/scripts/product-init/product-init_test.sh" ]]; then
  echo "==> phase17 script tests"
  bash "${ROOT}/scripts/product-init/product-init_test.sh"
  bash "${ROOT}/scripts/ci/docs-policy_test.sh"
  bash "${ROOT}/scripts/ci/product-owned_test.sh"
fi

echo "unit OK"
