#!/usr/bin/env bash
# Reproducible proof that the architecture gate rejects domain violations.
# Creates temporary probe files, expects golangci-lint/depguard to fail, then
# removes the probes (including on error).
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export PATH="$ROOT/.tools/bin:$PATH"

CORE_PROBE="internal/domain/identity/core/zz_depguard_probe.go"
API_PROBE="internal/domain/identity/api/zz_depguard_probe.go"
cleanup() {
  rm -f "$CORE_PROBE" "$API_PROBE"
}
trap cleanup EXIT

cat > "$CORE_PROBE" <<'PROBE'
package core

import "net/http"

var _ = http.MethodGet
PROBE

cat > "$API_PROBE" <<'PROBE'
package api

import _ "github.com/hardy-one/lobehub-native/internal/domain/conversation/store"
PROBE

output="$(golangci-lint run ./internal/domain/identity/... 2>&1)"
status=$?
printf '%s\n' "$output"
echo "depguard probe exit code: $status"

if [ "$status" -eq 0 ]; then
  echo "ERROR: expected depguard to report violations" >&2
  exit 1
fi
if ! grep -q "domain-core-pure" <<<"$output" || ! grep -q "domain-identity-no-cross-layer" <<<"$output"; then
  echo "ERROR: expected both depguard rules to fire" >&2
  exit 1
fi

echo "depguard probe OK"
