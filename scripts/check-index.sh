#!/usr/bin/env bash
set -euo pipefail
git diff --cached --check
git diff --cached --stat
if git grep --cached -IlE 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|AKIA[A-Z0-9]{16}|(https?|postgres(ql)?)://[^ /]+:[^ /]+@' --; then
  echo 'Review potential credential matches' >&2
  exit 1
else
  result=$?
  if [ "$result" != 1 ]; then exit "$result"; fi
fi
