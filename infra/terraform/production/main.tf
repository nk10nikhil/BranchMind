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
