#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

if [ "$#" -lt 1 ] || [ -z "$1" ]; then
  echo "usage: $0 <octarq-server-dir> [plugin...]" >&2
  exit 2
fi

if [ ! -d "$1" ]; then
  echo "FAIL: core server directory not found: $1" >&2
  exit 1
fi

core_server="$(cd "$1" && pwd)"
shift

if [ ! -f "$core_server/go.mod" ] || ! grep -qx 'module github.com/octarq-org/octarq/server' "$core_server/go.mod"; then
  echo "FAIL: $core_server is not github.com/octarq-org/octarq/server" >&2
  exit 1
fi

repo_root="$(cd "$(dirname "$0")/.." && pwd)"

modules=("$core_server")
all_plugins=()
for mod in "$repo_root"/*/go.mod; do
  dir="$(dirname "$mod")"
  if [ "$dir" = "$core_server" ]; then
    continue
  fi
  modules+=("$dir")
  all_plugins+=("$(basename "$dir")")
done

if [ "${#all_plugins[@]}" -eq 0 ]; then
  echo "FAIL: no plugin go.mod found under $repo_root" >&2
  exit 1
fi

if [ "$#" -gt 0 ]; then
  targets=("$@")
  for p in "${targets[@]}"; do
    if [ ! -f "$repo_root/$p/go.mod" ]; then
      echo "FAIL: unknown plugin '$p' (missing $repo_root/$p/go.mod)" >&2
      exit 1
    fi
  done
else
  targets=("${all_plugins[@]}")
fi

tmpwork="$(mktemp -d)"
trap 'rm -rf "$tmpwork"' EXIT

export GOWORK="$tmpwork/go.work"
go work init "${modules[@]}"

status=0
for p in "${targets[@]}"; do
  echo "=== contract smoke: $p ==="
  if ! (cd "$repo_root/$p" && go build ./... && go vet ./... && go test ./... -race -count=1); then
    echo "FAIL: $p failed contract smoke against $core_server" >&2
    status=1
  fi
done

exit "$status"
