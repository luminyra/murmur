#!/bin/sh
# Writes the local configuration that compose.yaml runs murmur with, once:
# murmur.local.toml, a copy of murmur.toml with a fresh database password and
# secrets key, and postgres-password, the same password for PostgreSQL. An
# existing murmur.local.toml is kept; a new one stops make dev until the
# console's app is filled in.
set -eu

cd "$(dirname "$0")"
if [ -e murmur.local.toml ]; then
    echo "deploy/murmur.local.toml exists; keeping it"
    exit 0
fi

trap 'rm -f murmur.local.toml.tmp' EXIT
password=$(openssl rand -hex 24)
key=$(openssl rand -base64 32)
awk -v password="$password" -v key="$key" '
/^\[/                                       { section = $1 }
section == "[database]" && /^password = ""/ { print "password = \"" password "\""; next }
section == "[secrets]" && /^key = ""/       { print "key = \"" key "\""; next }
{ print }
' murmur.toml > murmur.local.toml.tmp
printf '%s\n' "$password" > postgres-password
mv murmur.local.toml.tmp murmur.local.toml
echo "wrote deploy/murmur.local.toml and deploy/postgres-password: fill in console.app and cors_origins, then run make dev again" >&2
exit 1
