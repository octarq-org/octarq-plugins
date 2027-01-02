#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob

CORE_REMOTE="${CORE_REMOTE:-https://github.com/octarq-org/octarq.git}"
CORE_MODULE="github.com/octarq-org/octarq/server"
CORE_TAG_PREFIX="refs/tags/server/"

cd "$(dirname "$0")/.."

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT

if ! tags_out="$(git ls-remote --tags "$CORE_REMOTE" 'refs/tags/server/v*' 2>"$tmpdir/ls_remote.err")"; then
  err_msg="$(cat "$tmpdir/ls_remote.err" 2>/dev/null || true)"
  echo "FAIL: cannot list server tags from $CORE_REMOTE${err_msg:+ ($err_msg)}" >&2
  exit 1
fi

all_tags="$(printf '%s\n' "$tags_out" | awk '{print $2}' | sed -n 's#^refs/tags/server/\(v[0-9]*\.[0-9]*\.[0-9]*\)$#\1#p' | sort -u)"
latest_ver="$(printf '%s\n' "$all_tags" | sort -V | tail -n 1)"
if [ -z "$latest_ver" ]; then
  echo "FAIL: no released server/vX.Y.Z tag found in $CORE_REMOTE" >&2
  exit 1
fi
latest_tag="server/$latest_ver"

resolve_tag_sha() {
  local ver="$1"
  local tag_ref="${CORE_TAG_PREFIX}${ver}"
  local ls_out=""
  local rc=0
  ls_out="$(git ls-remote --exit-code "$CORE_REMOTE" "$tag_ref" "${tag_ref}^{}" 2>"$tmpdir/ls_remote.err")" || rc=$?
  if [[ "$rc" -eq 2 ]]; then
    echo "FAIL: tag $tag_ref not found in $CORE_REMOTE" >&2
    return 1
  elif [[ "$rc" -ne 0 ]]; then
    local err_msg
    err_msg="$(cat "$tmpdir/ls_remote.err" 2>/dev/null || true)"
    echo "FAIL: cannot resolve tag $tag_ref from $CORE_REMOTE${err_msg:+ ($err_msg)}" >&2
    return 1
  fi

  local direct_sha=""
  local peeled_sha=""
  local sha ref
  while IFS=$'\t' read -r sha ref; do
    if [[ "$ref" = "${tag_ref}^{}" ]]; then
      peeled_sha="$sha"
    elif [[ "$ref" = "$tag_ref" ]]; then
      direct_sha="$sha"
    fi
  done <<< "$ls_out"

  local resolved="${peeled_sha:-$direct_sha}"
  if [[ ! "$resolved" =~ ^[0-9a-f]{40}$ ]]; then
    echo "FAIL: tag $tag_ref in $CORE_REMOTE resolved to invalid SHA '$resolved'" >&2
    return 1
  fi
  printf '%s\n' "$resolved"
}

semver_gt() {
  local IFS=.
  local -a a b
  read -r -a a <<< "${1#v}"
  read -r -a b <<< "${2#v}"
  local i
  for i in 0 1 2; do
    if [ "${a[$i]:-0}" -gt "${b[$i]:-0}" ]; then return 0; fi
    if [ "${a[$i]:-0}" -lt "${b[$i]:-0}" ]; then return 1; fi
  done
  return 1
}

latest_sha="$(resolve_tag_sha "$latest_ver")"
echo "Latest released core tag: $latest_tag ($latest_sha)"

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
    if [[ "$ver" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      if [[ "$ver" == "$latest_ver" ]]; then
        echo "OK:   $dir pins $ver (latest released core tag)"
      elif printf '%s\n' "$all_tags" | grep -Fxq "$ver"; then
        echo "FAIL: $dir pins $ver, latest released core tag is $latest_tag ($latest_sha)"
        echo "      fix: (cd $dir && go get $CORE_MODULE@$latest_ver && go mod tidy)"
        status=1
      else
        echo "FAIL: $dir pins $ver, which is not a released server tag in $CORE_REMOTE"
        echo "      fix: (cd $dir && go get $CORE_MODULE@$latest_ver && go mod tidy)"
        status=1
      fi
    elif [[ "$ver" =~ ^v[0-9]+\.[0-9]+\.[0-9]+.*[-.][0-9]{14}-[0-9a-f]{12,40}$ ]]; then
      base="${ver%%-*}"
      if semver_gt "$base" "$latest_ver"; then
        echo "OK:   $dir pins $ver (commit after latest released core tag $latest_tag)"
      else
        echo "FAIL: $dir pins $ver, which is below latest released core tag $latest_tag ($latest_sha)"
        echo "      fix: (cd $dir && go get $CORE_MODULE@$latest_ver && go mod tidy)"
        status=1
      fi
    else
      echo "FAIL: $dir pins $CORE_MODULE $ver (expected released tag vX.Y.Z or pseudo-version with commit suffix)" >&2
      status=1
    fi
  done <<< "$vers"
done

if [ "$checked" -eq 0 ]; then
  echo "FAIL: no go.mod pins $CORE_MODULE" >&2
  exit 1
fi

if [ "$status" -ne 0 ]; then
  echo "core pin must not be behind latest released core tag $latest_tag" >&2
fi
exit "$status"