terraform {
  required_version = "= 1.17.3"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "= 6.75.0"
    }
  }
}

variable "environment" {
  type = string
  validation {
    condition     = contains(["staging", "production"], var.environment)
    error_message = "Expected staging or production."
  }
}

variable "account_id" {
  type = string
  validation {
    condition     = can(regex("^[0-9]{12}$", var.account_id))
    error_message = "Specify the approved AWS account."
  }
}

variable "region" {
  type = string
  validation {
    condition     = can(regex("^[a-z]{2}-[a-z]+-[1-9][0-9]*$", var.region))
    error_message = "Specify a commercial AWS region."
  }
}

variable "zones" {
  type = list(string)
  validation {
    condition     = length(var.zones) == 2 && length(distinct(var.zones)) == 2 && alltrue([for z in var.zones : can(regex("^${var.region}[a-z]$", z))])
    error_message = "Two distinct zones in the approved region are required."
  }
}

variable "certificate_arn" {
  type = string
  validation {
    condition     = can(regex("^arn:aws:acm:${var.region}:${var.account_id}:certificate/[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$", var.certificate_arn))
    error_message = "Expected an ACM certificate in the approved region and account."
  }
}

variable "alarm_topic_arn" {
  type = string
  validation {
    condition     = can(regex("^arn:aws:sns:${var.region}:${var.account_id}:[A-Za-z0-9_-]{1,256}$", var.alarm_topic_arn))
    error_message = "Expected a monitored SNS topic in the approved region and account."
  }
}

variable "image_digests" {
  type    = map(string)
  default = {}
  validation {
    condition     = length(var.image_digests) == 0 || (toset(keys(var.image_digests)) == toset(["web", "api", "coordinator"]) && alltrue([for digest in values(var.image_digests) : can(regex("^sha256:[0-9a-f]{64}$", digest))]))
    error_message = "Supply a complete set of three approved immutable image digests or omit all images."
  }
}

locals {
  name           = "branchmind-${var.environment}"
  production     = var.environment == "production"
  application    = toset(["web", "api", "coordinator"])
  ports          = { web = 3000, api = 8080 }
  db_roles       = { api = "bm_api", coordinator = "bm_scheduler" }
  zones          = { for i, zone in var.zones : zone => i }
  endpoint_zones = local.production ? var.zones : slice(var.zones, 0, 1)
  region_account = "${var.region}:${var.account_id}"
}
