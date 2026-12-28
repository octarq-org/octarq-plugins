#!/usr/bin/env bash
set -euo pipefail

CORE_REMOTE="${CORE_REMOTE:-https://github.com/octarq-org/octarq.git}"
CORE_REF="${CORE_REF:-refs/heads/main}"
CORE_MODULE="github.com/octarq-org/octarq/server"

cd "$(dirname "$0")/.."

head_sha="$(git ls-remote "$CORE_REMOTE" "$CORE_REF" | awk '{print $1; exit}')"
if [ -z "$head_sha" ]; then
  echo "FAIL: cannot resolve $CORE_REF from $CORE_REMOTE" >&2
  exit 1
fi

status=0
checked=0
for mod in */go.mod; do
  dir="$(dirname "$mod")"
  ver="$(grep -E "^[[:space:]]*(require[[:space:]]+)?$CORE_MODULE[[:space:]]" "$mod" | awk '{print $NF}' | head -1)"
  if [ -z "$ver" ]; then
    continue
  fi
  checked=$((checked + 1))
  if [[ "$ver" != *-* ]]; then
    echo "FAIL: $dir pins $CORE_MODULE $ver without a commit suffix" >&2
    status=1
    continue
  fi
  pinned="${ver##*-}"
  if [[ "$head_sha" == "$pinned"* ]]; then
    echo "OK:   $dir pins $pinned"
  else
    echo "FAIL: $dir pins $pinned, octarq main is $head_sha"
    echo "      fix: (cd $dir && go get $CORE_MODULE@$head_sha && go mod tidy)"
    status=1
  fi
done

if [ "$checked" -eq 0 ]; then
  echo "FAIL: no go.mod pins $CORE_MODULE" >&2
  exit 1
fi

if [ "$status" -ne 0 ]; then
  echo "core pin is behind octarq $CORE_REF ($head_sha)" >&2
fi
exit "$status"
