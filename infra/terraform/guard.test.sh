#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
fixture='{"format_version":"1.2","errored":false,"complete":true,"resource_changes":[{"module_address":"module.isolation","mode":"managed","provider_name":"registry.terraform.io/hashicorp/aws","type":"aws_s3_bucket","change":{"actions":["create"]}}]}'
jq -e -f guard.jq <<< "$fixture" >/dev/null
for change in \
  '.resource_changes[0].change.actions=["delete","create"]' \
  '.resource_changes[0].change.actions=["create","delete"]' \
  '.resource_changes[0].change.actions=["delete"]' \
  '.resource_changes[0].type="aws_instance"' \
  '.resource_changes[0].type="aws_internet_gateway"' \
  '.resource_changes[0].change.importing={"id":"unapproved"}' \
  '.resource_changes[0].module_address="other"' \
  '.complete=false' \
  '.resource_drift=[{}]' \
  '.resource_changes=[]'; do
  jq "$change" <<< "$fixture" | jq -f guard.jq | jq -e '. == false' >/dev/null
done
echo "Isolation plan guard accepted the synthetic create and rejected 10 unsafe plans."
