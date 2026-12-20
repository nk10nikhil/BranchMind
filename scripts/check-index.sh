#!/usr/bin/env bash
set -euo pipefail
git diff --cached --check
git diff --cached --stat
if git grep --cached -IlE 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|gh[pousr]_[A-Za-z0-9]{30,}|AKIA[A-Z0-9]{16}|(https?|postgres(ql)?)://[^ /]+:[^ /]+@' --; then
  echo 'Review potential credential matches' >&2
  exit 1
fi
