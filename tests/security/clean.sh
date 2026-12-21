#!/usr/bin/env bash
# Exercise the real clean entry point only inside a disposable synthetic repo.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
tmp="$(mktemp -d /tmp/bm-clean.XXXXXXXX)"
trap 'rm -r -- "$tmp" </dev/null' EXIT
git init -q --template= "$tmp/checkout"
mkdir -p "$tmp/checkout/scripts"
cp scripts/clean.sh "$tmp/checkout/scripts/"
cp .gitignore "$tmp/checkout/"
cd "$tmp/checkout"
mkdir -p apps/web/.next/cache .branchmind
first=apps/web/tsconfig.tsbuildinfo
second=apps/web/.next/cache/.tsbuildinfo
cache='{"fileNames":["app.ts"],"fileInfos":["abc"],"version":"6.0.0"}'
printf %s "$cache" > "$first"
printf %s "$cache" > "$second"
echo keep > .branchmind/evidence
echo keep > apps/web/.next/cache/sibling
echo keep > apps/web/.env.local
scripts/clean.sh
scripts/clean.sh
[[ ! -e "$first" && ! -e "$second" ]]
for file in .branchmind/evidence apps/web/.next/cache/sibling apps/web/.env.local; do
  grep -qx keep "$file"
done

refused() {
  if scripts/clean.sh "$@" 2>"$tmp/error"; then
    echo 'Cleanup accepted an unsafe path or argument.' >&2
    exit 1
  fi
  grep -Eq 'Refusing cleanup|without arguments' "$tmp/error"
  [[ "$(cat "$first")" == "$cache" ]]
}
printf %s "$cache" > "$first"
refused --all
printf %s "$cache" > "$tmp/.tsbuildinfo"
ln -s "$tmp/.tsbuildinfo" "$second"
refused
unlink "$second"
ln -s "$tmp/absent" "$second"
refused
unlink "$second"
ln "$tmp/.tsbuildinfo" "$second"
refused
unlink "$second"
mv apps/web/.next/cache apps/web/.next/saved
ln -s "$tmp" apps/web/.next/cache
refused
[[ "$(cat "$tmp/.tsbuildinfo")" == "$cache" ]]
unlink apps/web/.next/cache
mv apps/web/.next/saved apps/web/.next/cache
echo keep > "$second"
refused
grep -qx keep "$second"
printf %s "$cache" > "$second"
git add -f -- "$second"
refused
[[ "$(cat "$second")" == "$cache" ]]
echo 'Cleanup boundaries passed.'
