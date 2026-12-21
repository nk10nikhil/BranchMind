#!/usr/bin/env bash
# Only the two TypeScript incremental caches. Never walk a tree to delete it.
set -euo pipefail
cd -P "$(dirname "$0")/.."
root="$PWD"
if [[ $# != 0 || "$EUID" == 0 || ! -O . || "$(git rev-parse --show-toplevel)" != "$root" ]]; then
  echo 'Run make clean without arguments as the owner of this checkout.' >&2
  exit 2
fi
command -v jq >/dev/null || { echo 'Install jq to validate TypeScript build caches.' >&2; exit 2; }

refuse() {
  echo "Refusing cleanup of unexpected path $1" >&2
  exit 1
}

# Pin the current directory before inspecting or unlinking a file. Validate
# every candidate first so a bad second path doesn't cause partial cleanup.
check_cache() (
  local action=$1 path=$2 part parent="$root" file
  local -a parts
  IFS=/ read -ra parts <<<"$path"
  file=${parts[-1]}
  unset 'parts[-1]'
  for part in "${parts[@]}"; do
    [[ ! -L "$part" ]] || refuse "$path"
    [[ -e "$part" ]] || return 0
    [[ -d "$part" && -O "$part" ]] || refuse "$path"
    cd -P "$part"
    parent="$parent/$part"
    [[ "$PWD" == "$parent" ]] || refuse "$path"
  done
  [[ ! -L "$file" ]] || refuse "$path"
  [[ -e "$file" ]] || return 0
  [[ -O "$file" && -f "$file" ]] || refuse "$path"
  [[ "$(stat -c %h -- "$file")" == 1 ]] || refuse "$path"
  git check-ignore -q -- "$file" || refuse "$path"
  # Avoid parsing arbitrary large files or exposing their contents on error.
  (( $(stat -c %s -- "$file") <= 33554432 )) || refuse "$path"
  jq -se 'length == 1 and (.[0] |
      (.fileNames | type == "array" and length > 0) and
      (.fileInfos | type == "array") and (.version | type == "string"))' \
    "$file" >/dev/null 2>&1 || refuse "$path"
  if [[ "$action" == remove ]]; then
    unlink -- "$file"
    echo "Removed $path"
  fi
)

for action in validate remove; do
  check_cache "$action" apps/web/tsconfig.tsbuildinfo
  check_cache "$action" apps/web/.next/cache/.tsbuildinfo
done
