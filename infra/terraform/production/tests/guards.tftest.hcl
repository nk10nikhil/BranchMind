mock_provider "aws" {}
variables {
  target = {
    account_id           = "000000000000"
    environment          = "production"
    region               = "us-east-1"
    zones                = ["us-east-1a", "us-east-1b"]
    budget_usd_per_month = 1
  }
}

run "production_requires_two_zones" {
  command = plan
  assert {
    condition     = module.isolation.subnet_count == 2
    error_message = "Production requires two subnets."
  }
}

run "reject_unfunded" {
  command = plan
  variables {
    target = merge(var.target, { budget_usd_per_month = 0 })
  }
  expect_failures = [var.target]
}

run "reject_misrouted" {
  command = plan
  variables {
    target = merge(var.target, { environment = "staging" })
  }
  expect_failures = [var.target]
}

run "private_platform" {
  command = plan
  variables {
    target = {
      account_id           = "000000000000"
      environment          = "production"
      region               = "us-east-1"
      zones                = ["us-east-1a", "us-east-1b"]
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
