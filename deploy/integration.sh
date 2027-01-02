#!/bin/sh
# Runs the tests tagged integration, with the race detector, against a
# PostgreSQL: the one that MURMUR_TEST_DATABASE_URL names, or else a
# disposable one from Compose. The end-to-end tests embed their own NATS
# server and stand in for ward.
set -eu

cd "$(dirname "$0")/.."

go_bin=${1:-go}
if [ "$#" -gt 0 ]; then shift; fi
export GOWORK=${GOWORK:-off}

if [ -n "${MURMUR_TEST_DATABASE_URL:-}" ]; then
    exec "$go_bin" test -p 3 -race -count=1 -parallel=4 -tags=integration "$@" ./...
fi

project=murmur-integration-$(openssl rand -hex 6)

# A throwaway database password, given to Compose's PostgreSQL through an
# override of its secret, so the developer's deploy/postgres-password is
# neither needed nor touched.
scratch=$(mktemp -d)
password=$(openssl rand -hex 24)
printf '%s\n' "$password" > "$scratch/postgres-password"
chmod 644 "$scratch/postgres-password"
cat > "$scratch/compose.yaml" <<YAML
secrets:
  postgres_password:
    file: $scratch/postgres-password
YAML

compose() {
    docker compose --project-name "$project" --file deploy/compose.yaml --file "$scratch/compose.yaml" "$@"
}
cleanup() {
    compose down --volumes --remove-orphans
    rm -rf "$scratch"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

compose up --wait postgres
database=$(compose port postgres 5432)
MURMUR_TEST_DATABASE_URL="postgres://murmur:$password@$database/murmur?sslmode=disable"
export MURMUR_TEST_DATABASE_URL

"$go_bin" test -p 3 -race -count=1 -parallel=4 -tags=integration "$@" ./...
