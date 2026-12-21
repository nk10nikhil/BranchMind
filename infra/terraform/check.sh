#!/usr/bin/env bash
# Schema checks and mocked plan assertions only. Never configure a live backend.
set -euo pipefail
cd "$(dirname "$0")"
terraform fmt -check -recursive
./guard.test.sh
./platform-test/check.sh
for environment in staging production; do
  terraform -chdir="$environment" init -backend=false -input=false -lockfile=readonly -no-color
  terraform -chdir="$environment" validate -no-color
  terraform -chdir="$environment" test -no-color
done
