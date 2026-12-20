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
