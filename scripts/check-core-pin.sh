#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

CORE_REMOTE="${CORE_REMOTE:-https://github.com/octarq-org/octarq.git}"
CORE_REF="${CORE_REF:-refs/heads/main}"
CORE_MODULE="github.com/octarq-org/octarq/server"

cd "$(dirname "$0")/.."

head_sha="$(git ls-remote "$CORE_REMOTE" "$CORE_REF" | awk -v ref="$CORE_REF" '$2 == ref { print $1; exit }')" || head_sha=""
if [[ ! "$head_sha" =~ ^[0-9a-f]{40}$ ]]; then
  echo "FAIL: cannot resolve valid commit SHA for $CORE_REF from $CORE_REMOTE" >&2
  exit 1
fi

status=0
checked=0
for mod in */go.mod; do
  dir="$(dirname "$mod")"
  vers="$(awk -v mod="$CORE_MODULE" '
    { sub(/\r$/, "") }
    /^[ \t]*require[ \t]*\(/ { in_req = 1; next }
    in_req && /^[ \t]*\)/ { in_req = 0; next }
    $1 == "require" && $2 == mod { print (NF >= 3 ? $3 : "<missing>"); next }
    in_req && $1 == mod { print (NF >= 2 ? $2 : "<missing>"); next }
  ' "$mod")"
  if [ -z "$vers" ]; then
    continue
  fi
  while IFS= read -r ver; do
    checked=$((checked + 1))
    if [[ "$ver" != *-* ]]; then
      echo "FAIL: $dir pins $CORE_MODULE $ver without a commit suffix" >&2
      status=1
      continue
    fi
    pinned="${ver##*-}"
    if [[ ! "$pinned" =~ ^[0-9a-f]{12,40}$ ]]; then
      echo "FAIL: $dir pins $CORE_MODULE $ver with invalid commit suffix '$pinned'" >&2
      status=1
      continue
    fi
    if [[ "$head_sha" == "$pinned"* ]]; then
      echo "OK:   $dir pins $pinned"
    else
      echo "FAIL: $dir pins $pinned, octarq main is $head_sha"
      echo "      fix: (cd $dir && go get $CORE_MODULE@$head_sha && go mod tidy)"
      status=1
    fi
  done <<< "$vers"
done

if [ "$checked" -eq 0 ]; then
  echo "FAIL: no go.mod pins $CORE_MODULE" >&2
  exit 1
fi

if [ "$status" -ne 0 ]; then
  echo "core pin is behind octarq $CORE_REF ($head_sha)" >&2
fi
exit "$status"
