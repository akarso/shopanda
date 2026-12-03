#!/usr/bin/env bash
# DSN-gated integration suite (portable CI contract, Phase 17).
# Requires: go, jq, SHOPANDA_TEST_DSN (non-empty).
# Optional: SHOPANDA_TEST_REDIS_URL pointing at Redis 5.x — when set, the
# Redis 5 job-queue repair canary must pass (must not skip).
# Usage: bash scripts/ci/integration.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "${ROOT}"

if [[ -z "${SHOPANDA_TEST_DSN:-}" ]]; then
  echo "ERROR: SHOPANDA_TEST_DSN is empty or unset" >&2
  exit 1
fi

if ! command -v jq >/dev/null 2>&1; then
  echo "ERROR: jq is required to parse go test -json output" >&2
  exit 1
fi

pkgs=(
  ./internal/infrastructure/postgres/...
  ./internal/platform/migrate/...
  ./internal/seed/
  ./internal/application/tax/
  ./plugins/b2b/...
)
if [[ -n "${SHOPANDA_TEST_REDIS_URL:-}" ]]; then
  pkgs+=(./internal/infrastructure/redis/)
fi

json="$(mktemp)"
trap 'rm -f "$json"' EXIT

# Serialize packages (-p 1): multiple packages call migrate.Run on the same DB.
# Capture exit without aborting the shell so we can report JSON failures.
set +e
go test -p 1 -count=1 -json "${pkgs[@]}" >"$json"
status=$?
set -e

if [[ "$status" -ne 0 ]]; then
  echo "ERROR: go test failed with exit $status" >&2
  jq -r 'select(.Action=="fail") | "FAIL \(.Package) \(.Test // "")"' "$json" >&2 || true
  exit "$status"
fi

# go test -json is NDJSON: slurping (-s) is required for aggregate counts.
# Without -s, each event emits its own length and bash [[ -ne 0 ]] may only see the first 0.
skip_count="$(jq -sr '[.[] | select(.Action=="skip" and .Test != null)] | length' "$json")"
if [[ "$skip_count" -ne 0 ]]; then
  echo "ERROR: $skip_count test(s) skipped while SHOPANDA_TEST_DSN is set:" >&2
  jq -r 'select(.Action=="skip" and .Test != null) | "SKIP \(.Package) \(.Test)"' "$json" >&2
  jq -r 'select(.Action=="output" and (.Output|test("SHOPANDA_TEST_DSN|--- SKIP"))) | .Output' "$json" >&2 || true
  exit 1
fi

# Canaries: known DSN-backed tests must pass (proves DB suite actually ran).
canaries=(
  "github.com/akarso/shopanda/internal/infrastructure/postgres|TestProductRepo_CreateAndFindByID"
  "github.com/akarso/shopanda/plugins/b2b/groups|TestPostgresRepo_SaveListFind"
  "github.com/akarso/shopanda/internal/application/tax|TestServiceSave_PostgresMirror"
  "github.com/akarso/shopanda/internal/infrastructure/postgres|TestConfigurableVariantBindingRepo_ReplaceListUniqueAndCascade"
)
if [[ -n "${SHOPANDA_TEST_REDIS_URL:-}" ]]; then
  canaries+=(
    "github.com/akarso/shopanda/internal/infrastructure/redis|TestJobQueue_RepairStaleReclaim_Redis5"
  )
fi
for c in "${canaries[@]}"; do
  pkg="${c%%|*}"
  test="${c##*|}"
  if ! jq -se --arg p "$pkg" --arg t "$test" \
    'any(.[]; .Action=="pass" and .Package==$p and .Test==$t)' "$json" >/dev/null; then
    echo "ERROR: canary DSN test did not pass: $pkg $test" >&2
    exit 1
  fi
done

pass_tests="$(jq -sr '[.[] | select(.Action=="pass" and .Test != null)] | length' "$json")"
echo "Integration suite OK: $pass_tests test(s) passed, 0 skipped (go test -p 1)."
