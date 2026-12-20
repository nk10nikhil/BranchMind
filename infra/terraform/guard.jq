# Review the exact Terraform JSON plan without writing it to disk.
# During isolation bring-up reject any resource type outside the sealed stack,
# imports, drift, deferred operations, removals, replacements and updates.
def allowed:
  .mode == "managed" and
  .module_address == "module.isolation" and
  .provider_name == "registry.terraform.io/hashicorp/aws" and
  (.change.actions == ["no-op"] or .change.actions == ["create"]) and
  (.change.importing == null) and
  (.type as $type | [
    "aws_vpc", "aws_default_security_group", "aws_subnet",
    "aws_network_acl", "aws_route_table", "aws_route_table_association",
    "aws_s3_bucket", "aws_s3_bucket_public_access_block",
    "aws_s3_bucket_ownership_controls", "aws_s3_bucket_policy",
    "aws_s3_bucket_server_side_encryption_configuration",
    "aws_s3_bucket_versioning", "aws_s3_bucket_lifecycle_configuration"
  ] | index($type) != null);

(.format_version | startswith("1.")) and
.errored == false and .complete == true and
(.resource_drift | length == 0) and
(.deferred_changes | length == 0) and
(.resource_changes | type == "array" and length > 0 and all(.[]; allowed))
