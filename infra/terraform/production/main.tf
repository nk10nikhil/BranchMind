terraform {
  required_version = "= 1.17.3"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "= 6.75.0"
    }
  }
  backend "s3" {
    key          = "branchmind/production/isolation.tfstate"
    encrypt      = true
    use_lockfile = true
  }
}

variable "target" {
  type = object({
    account_id           = string
    region               = string
    zones                = list(string)
    environment          = string
    budget_usd_per_month = number
  })
  nullable = false
  validation {
    condition = (
      var.target.environment == "production" &&
      can(regex("^[0-9]{12}$", var.target.account_id)) &&
      can(regex("^[a-z]{2}-[a-z]+-[1-9][0-9]*$", var.target.region)) &&
      var.target.budget_usd_per_month > 0
    )
    error_message = "Supply the approved production account, region and monthly budget."
  }
}

provider "aws" {
  region              = var.target.region
  allowed_account_ids = [var.target.account_id]
  default_tags {
    tags = {
      Project     = "BranchMind"
      Environment = "production"
      ManagedBy   = "Terraform"
    }
  }
}

module "isolation" {
  source      = "../modules/isolation"
  environment = "production"
  region      = var.target.region
  zones       = var.target.zones
}

variable "platform" {
  description = "Omit to plan execution isolation alone. Supplying identifiers adds billable resources even with no tasks."
  type = object({
    zones           = list(string)
    certificate_arn = string
    alarm_topic_arn = string
    image_digests   = optional(map(string), {})
  })
  default = null
}

module "platform" {
  for_each        = var.platform == null ? {} : { private = var.platform }
  source          = "../modules/platform"
  environment     = var.target.environment
  region          = var.target.region
  account_id      = var.target.account_id
  zones           = each.value.zones
  certificate_arn = each.value.certificate_arn
  alarm_topic_arn = each.value.alarm_topic_arn
  image_digests   = each.value.image_digests
}

output "platform_sizing" {
  value = one([for instance in module.platform : instance.cost_inputs])
}
