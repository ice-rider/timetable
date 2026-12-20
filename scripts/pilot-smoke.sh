#!/usr/bin/env bash
# Run the three-layer synthetic HTTP workflow against a dedicated PostgreSQL.
set -euo pipefail

root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
command -v go >/dev/null || { echo "Install Go 1.26 or newer." >&2; exit 1; }

with_crash=0
case "${1:-}" in
  "") ;;
  --with-crash-recovery) with_crash=1 ;;
  *) echo "Usage: bash scripts/pilot-smoke.sh [--with-crash-recovery]" >&2; exit 2 ;;
esac
[[ $# -le 1 ]] || { echo "Too many arguments." >&2; exit 2; }

run_checks() {
  cd -- "$root/backend"
  # Include the editor's version/branch isolation and the semester reserve
  # case; both need the same dedicated PostgreSQL rather than a mocked store.
  go test -count=1 -timeout=90s \
    -run '^Test(SyntheticPilotThreeForms|DatasetCourseEditorPinsSettingForNewScenariosAndForks|SemesterDraftCompleteWithExternalVUCProjection)$' \
    -v ./internal/api
  if (( with_crash )); then
    # This additional check kills only the Go test's own worker fake process
    # once it writes two durable checkpoints, then restores from PostgreSQL.
    env -u TIMETABLE_CRASH_CHILD_DB TIMETABLE_CRASH_TEST=1 \
      go test -count=1 -timeout=150s -run '^TestSearchProcessCrash$' -v ./internal/api
  fi
}

# An explicitly supplied URL is useful on systems without Docker. The test
# creates and drops its own fresh database; don't pass production credentials.
if [[ -n ${TEST_DATABASE_URL:-} ]]; then
  : "${TT_ALLOW_EXISTING_TEST_POSTGRES:?Set TT_ALLOW_EXISTING_TEST_POSTGRES=1 for a dedicated local test server}"
  [[ $TT_ALLOW_EXISTING_TEST_POSTGRES == 1 ]] || { echo "Expected TT_ALLOW_EXISTING_TEST_POSTGRES=1" >&2; exit 1; }
  run_checks
  exit
fi

command -v docker >/dev/null || { echo "Install Docker Compose or supply a dedicated TEST_DATABASE_URL." >&2; exit 1; }
command -v openssl >/dev/null || { echo "Install openssl to generate isolated test credentials." >&2; exit 1; }
[[ -z ${DOCKER_CONTEXT:-} && -z ${DOCKER_HOST:-} ]] || { echo "Use a local default Docker context, or supply a dedicated TEST_DATABASE_URL." >&2; exit 1; }
[[ $(docker context show) == default ]] || { echo "Switch to the default local Docker context for this test." >&2; exit 1; }
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix://* ]] || { echo "The default Docker context is not a local Unix socket." >&2; exit 1; }

umask 077
scratch="$(mktemp -d)"
project="timetable-test-$(openssl rand -hex 8)"
secret="$(openssl rand -hex 24)"
compose() {
  docker compose --env-file "$scratch/empty.env" -p "$project" -f "$scratch/compose.yaml" "$@"
}
cleanup() {
  local result=$?
  trap - EXIT
  if [[ -f $scratch/compose.yaml ]]; then
    compose down -v >&2 || result=1
  fi
  rm -f -- "$scratch/compose.yaml" "$scratch/empty.env"
  rmdir -- "$scratch"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
: > "$scratch/empty.env"
cat > "$scratch/compose.yaml" <<YAML
services:
  postgres:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: pilot
      POSTGRES_PASSWORD: $secret
      POSTGRES_DB: postgres
    ports:
      - target: 5432
        host_ip: 127.0.0.1
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "pilot", "-d", "postgres"]
      interval: 1s
      timeout: 2s
      retries: 45
YAML
compose up -d --wait --wait-timeout 60 postgres
address="$(compose port postgres 5432)"
[[ $address =~ ^127\.0\.0\.1:[0-9]+$ ]] || { echo "Unexpected DB address: $address" >&2; exit 1; }
export TEST_DATABASE_URL="postgres://pilot:$secret@$address/postgres?sslmode=disable"
run_checks
