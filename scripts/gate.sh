#!/usr/bin/env bash
set -euo pipefail

exclude="${GATE_EXCLUDE:-^$}"
budget="${GATE_TEST_TIMEOUT:-150s}"
name="gokit-gate-$$-$RANDOM"
phrase="gate$RANDOM$RANDOM"
log="$(mktemp)"
keep_log=0

cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; [ "$keep_log" = 1 ] || rm -f "$log"; }
trap cleanup EXIT

echo "== gate step: postgres ($name)"
docker run -d --rm --name "$name" -e POSTGRES_PASSWORD="$phrase" -p 127.0.0.1::5432 postgres:17 -c max_connections=400 >/dev/null
port="$(docker port "$name" 5432/tcp | head -n 1 | sed 's/.*://')"
[ -n "$port" ] || { echo "gate: no host port for $name" >&2; exit 1; }
for _ in $(seq 1 60); do
  docker exec "$name" psql -h 127.0.0.1 -U postgres -tAc 'SELECT 1' >/dev/null 2>&1 && break
  sleep 1
done
docker exec "$name" psql -h 127.0.0.1 -U postgres -tAc 'SELECT 1' >/dev/null
export GOKIT_TEST_PG_DSN="postgres://postgres:${phrase}@127.0.0.1:${port}/postgres?sslmode=disable"

echo "== gate step: lint"
golangci-lint run ./...
if [ -d cmd/housevet ]; then go run ./cmd/housevet ./...; else go tool housevet ./...; fi
go vet ./...

echo "== gate step: compile every test"
go test -count=1 -run '^$' ./... >/dev/null

mapfile -t pkgs < <(go list ./... | grep -Ev "$exclude")
[ "${#pkgs[@]}" -gt 0 ] || { echo "gate: no package left after GATE_EXCLUDE=$exclude" >&2; exit 1; }
echo "== gate step: test ${#pkgs[@]} packages ${GATE_RACE:-} (excluded: $exclude)"
set +e
go test -count=1 -timeout "$budget" ${GATE_RACE:-} -v "${pkgs[@]}" > "$log" 2>&1
status=$?
set -e
grep -E '^(--- FAIL|FAIL|ok|panic)' "$log" || true
if [ "$status" -ne 0 ] || grep -qE '^(--- FAIL|FAIL)' "$log"; then
  keep_log=1; echo "gate: tests failed; full output kept in $log" >&2; exit 1
fi
skips="$(grep -c -- '--- SKIP' "$log" || true)"
if [ "$skips" -gt 0 ] && [ "${GATE_ALLOW_SKIP:-0}" != 1 ]; then
  grep -- '--- SKIP' "$log" >&2; echo "gate: $skips skipped tests; a gate never skips silently" >&2; exit 1
fi
echo "gate: $(grep -c -- '--- PASS' "$log") passed, $skips skipped"
