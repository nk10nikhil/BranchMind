mock_provider "aws" {}

run "seal_execution_network" {
  command = plan
  module {
    source = "../modules/isolation"
  }
  variables {
    environment = "staging"
    region      = "us-east-1"
    zones       = ["us-east-1a"]
  }
  assert {
    condition = (
      !aws_vpc.execution.enable_dns_support &&
      !aws_vpc.execution.enable_dns_hostnames &&
      !aws_vpc.execution.assign_generated_ipv6_cidr_block &&
      length(aws_subnet.execution) == 1 &&
      !aws_subnet.execution["us-east-1a"].map_public_ip_on_launch &&
      length(aws_network_acl.closed.ingress) == 0 &&
      length(aws_network_acl.closed.egress) == 0 &&
      length(aws_default_security_group.closed.ingress) == 0 &&
      length(aws_default_security_group.closed.egress) == 0 &&
      length(aws_route_table.local_only.route) == 0
    )
    error_message = "Browser network must remain sealed."
  }
  assert {
    condition = (
      !aws_s3_bucket.evidence.force_destroy &&
      aws_s3_bucket_public_access_block.evidence.block_public_acls &&
      aws_s3_bucket_public_access_block.evidence.block_public_policy &&
      aws_s3_bucket_public_access_block.evidence.ignore_public_acls &&
      aws_s3_bucket_public_access_block.evidence.restrict_public_buckets &&
      aws_s3_bucket_versioning.evidence.versioning_configuration[0].status == "Enabled" &&
      one(aws_s3_bucket_server_side_encryption_configuration.evidence.rule).apply_server_side_encryption_by_default[0].sse_algorithm == "AES256" &&
      aws_s3_bucket_lifecycle_configuration.evidence.rule[0].expiration[0].days == 7 &&
      aws_s3_bucket_lifecycle_configuration.evidence.rule[0].noncurrent_version_expiration[0].noncurrent_days == 1 &&
      aws_s3_bucket_lifecycle_configuration.evidence.rule[0].abort_incomplete_multipart_upload[0].days_after_initiation == 1
    )
    error_message = "Evidence protection failed."
  }
}

run "staging_target" {
  command = plan
  variables {
    target = {
      account_id           = "000000000000"
      environment          = "staging"
      region               = "us-east-1"
      zones                = ["us-east-1a"]
      budget_usd_per_month = 1
    }
  }
  assert {
    condition     = module.isolation.subnet_count == 1
    error_message = "Staging requires a single subnet."
  }
}

run "reject_region_mix" {
  command = plan
  module {
    source = "../modules/isolation"
  }
  variables {
    environment = "staging"
    region      = "us-east-1"
    zones       = ["us-west-2b"]
  }
  expect_failures = [var.zones]
}

run "private_platform" {
  command = plan
  variables {
    target = {
      account_id           = "000000000000"
      environment          = "staging"
      region               = "us-east-1"
      zones                = ["us-east-1a"]
      budget_usd_per_month = 1
    }
    platform = {
      zones           = ["us-east-1a", "us-east-1b"]
      certificate_arn = "arn:aws:acm:us-east-1:000000000000:certificate/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
      alarm_topic_arn = "arn:aws:sns:us-east-1:000000000000:synthetic-alerts"
    }
  }
  assert {
    condition     = (output.platform_sizing.active_tasks == 0 && output.platform_sizing.multi_az == (var.target.environment == "production"))
    error_message = "Check regional profile and prevent any service starts."
  }
}
