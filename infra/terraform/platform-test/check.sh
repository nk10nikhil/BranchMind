#!/usr/bin/env bash
# No cloud backend, AWS credentials or live resources. All test runs use plan
# mode and the Terraform mock provider.
set -euo pipefail
cd "$(dirname "$0")"
terraform fmt -check -recursive .
terraform fmt -check ../modules/platform
terraform init -input=false -backend=false -lockfile=readonly -no-color
terraform validate -no-color
terraform test -no-color
