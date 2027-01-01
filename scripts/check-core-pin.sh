#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

CORE_REMOTE="${CORE_REMOTE:-https://github.com/octarq-org/octarq.git}"
CORE_REF="${CORE_REF:-refs/heads/main}"
CORE_MODULE="github.com/octarq-org/octarq/server"
CORE_DEPTH="${CORE_DEPTH:-50}"
DIST_PREFIX="server/webembed/dist"

cd "$(dirname "$0")/.."

if ! [[ "$CORE_DEPTH" =~ ^[1-9][0-9]*$ ]]; then
  echo "FAIL: CORE_DEPTH must be a positive integer, got '$CORE_DEPTH'" >&2
  exit 1
fi

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

if ! git -C "$tmpdir" init --quiet; then
  echo "FAIL: cannot initialize temporary git repository" >&2
  exit 1
fi

if ! git -C "$tmpdir" fetch --quiet --depth="$CORE_DEPTH" "$CORE_REMOTE" "$CORE_REF"; then
  echo "FAIL: cannot fetch $CORE_REF (depth=$CORE_DEPTH) from $CORE_REMOTE" >&2
  exit 1
fi

head_sha="$(git -C "$tmpdir" rev-parse --verify FETCH_HEAD 2>/dev/null || true)"
if [[ ! "$head_sha" =~ ^[0-9a-f]{40}$ ]]; then
  echo "FAIL: cannot resolve valid commit SHA for $CORE_REF from $CORE_REMOTE" >&2
  exit 1
fi

non_dist_sha="$(git -C "$tmpdir" log -n 1 --format=%H FETCH_HEAD -- server ":(exclude)$DIST_PREFIX" 2>/dev/null || true)"
if [[ -n "$non_dist_sha" && ! "$non_dist_sha" =~ ^[0-9a-f]{40}$ ]]; then
  echo "FAIL: invalid server commit SHA '$non_dist_sha' for $CORE_REF" >&2
  exit 1
fi

if [[ "$head_sha" != "$non_dist_sha" && -z "$non_dist_sha" ]]; then
  echo "FAIL: no server commit found in the latest $CORE_DEPTH commits of $CORE_REF (head=$head_sha)" >&2
  exit 1
fi

resolve_tag_sha() {
  local ver="$1"
  local cache_file="$tmpdir/tag_${ver}.sha"
  if [ -f "$cache_file" ]; then
    cat "$cache_file"
    return 0
  fi

  local tag_ref="refs/tags/server/$ver"
  local ls_out=""
  local rc=0
  ls_out="$(git ls-remote --exit-code "$CORE_REMOTE" "$tag_ref" "${tag_ref}^{}" 2>"$tmpdir/ls_remote.err")" || rc=$?
  if [ "$rc" -eq 2 ]; then
    echo "FAIL: tag $tag_ref not found in $CORE_REMOTE" >&2
    return 1
  elif [ "$rc" -ne 0 ]; then
    local err_msg
    err_msg="$(cat "$tmpdir/ls_remote.err" 2>/dev/null || true)"
    echo "FAIL: cannot resolve tag $tag_ref from $CORE_REMOTE${err_msg:+ ($err_msg)}" >&2
    return 1
  fi

  local peeled_sha=""
  local direct_sha=""
  local sha ref
  while IFS=$'\t' read -r sha ref; do
    if [ "$ref" = "${tag_ref}^{}" ]; then
      peeled_sha="$sha"
    elif [ "$ref" = "$tag_ref" ]; then
      direct_sha="$sha"
    fi
  done <<< "$ls_out"

  local resolved="${peeled_sha:-$direct_sha}"
  if [[ ! "$resolved" =~ ^[0-9a-f]{40}$ ]]; then
    echo "FAIL: tag $tag_ref in $CORE_REMOTE resolved to invalid SHA '$resolved'" >&2
    return 1
  fi

  printf '%s\n' "$resolved" > "$cache_file"
  printf '%s\n' "$resolved"
}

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
    if [[ "$ver" =~ ^v[0-9]+\.[0-9]+\.[0-9]+.*[-.][0-9]{14}-[0-9a-f]{12,40}$ ]]; then
      pinned="${ver##*-}"
      if [[ "$head_sha" == "$pinned"* ]]; then
        echo "OK:   $dir pins $pinned"
      elif [[ -n "$non_dist_sha" && "$non_dist_sha" == "$pinned"* ]]; then
        echo "OK:   $dir pins $pinned (latest server commit; skipped HEAD $head_sha, which changes no server code)"
      else
        target_sha="${non_dist_sha:-$head_sha}"
        if [[ "$head_sha" != "$target_sha" ]]; then
          echo "FAIL: $dir pins $pinned, octarq main latest server commit is $target_sha (HEAD $head_sha changes no server code)"
        else
          echo "FAIL: $dir pins $pinned, octarq main is $head_sha"
        fi
        echo "      fix: (cd $dir && go get $CORE_MODULE@$target_sha && go mod tidy)"
        status=1
      fi
    elif [[ "$ver" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+(\.[0-9A-Za-z]+)*)?$ ]]; then
      pinned="$(resolve_tag_sha "$ver")" || {
        echo "FAIL: $dir pins $CORE_MODULE $ver whose tag refs/tags/server/$ver could not be resolved from $CORE_REMOTE" >&2
        status=1
        continue
      }
      if [[ "$head_sha" == "$pinned" ]]; then
        echo "OK:   $dir pins $ver ($pinned)"
      elif [[ -n "$non_dist_sha" && "$non_dist_sha" == "$pinned" ]]; then
        echo "OK:   $dir pins $ver ($pinned; latest server commit; skipped HEAD $head_sha, which changes no server code)"
      else
        target_sha="${non_dist_sha:-$head_sha}"
        if [[ "$head_sha" != "$target_sha" ]]; then
          echo "FAIL: $dir pins $ver ($pinned), octarq main latest server commit is $target_sha (HEAD $head_sha changes no server code)"
        else
          echo "FAIL: $dir pins $ver ($pinned), octarq main is $head_sha"
        fi
        echo "      fix: (cd $dir && go get $CORE_MODULE@$target_sha && go mod tidy)"
        status=1
      fi
    else
      echo "FAIL: $dir pins $CORE_MODULE $ver (expected exact tag vX.Y.Z or pseudo-version with commit suffix)" >&2
      status=1
    fi
  done <<< "$vers"
done

if [ "$checked" -eq 0 ]; then
  echo "FAIL: no go.mod pins $CORE_MODULE" >&2
  exit 1
fi

if [ "$status" -ne 0 ]; then
  if [[ -n "$non_dist_sha" && "$head_sha" != "$non_dist_sha" ]]; then
    echo "core pin is behind octarq $CORE_REF server commit $non_dist_sha (HEAD $head_sha changes no server code)" >&2
  else
    echo "core pin is behind octarq $CORE_REF ($head_sha)" >&2
  fi
fi
exit "$status"
