terraform {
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
    error_message = "Choose staging or production."
  }
}
variable "region" {
  type = string
}
variable "zones" {
  type = list(string)
  validation {
    condition = (
      length(var.zones) == (var.environment == "production" ? 2 : 1) &&
      length(distinct(var.zones)) == length(var.zones) &&
      alltrue([for z in var.zones : can(regex("^${var.region}[a-z]$", z))])
    )
    error_message = "Provide one regional zone for staging or two distinct regional zones for production."
  }
}

# Preserve an isolated, sealed network until broker and egress paths are
# independently proven. No peering, NAT, Internet gateways or public IPs.
resource "aws_vpc" "execution" {
  cidr_block                       = var.environment == "production" ? "10.242.0.0/20" : "10.241.0.0/20"
  enable_dns_support               = false
  enable_dns_hostnames             = false
  assign_generated_ipv6_cidr_block = false
}

resource "aws_default_security_group" "closed" {
  vpc_id  = aws_vpc.execution.id
  ingress = []
  egress  = []
}

resource "aws_subnet" "execution" {
  for_each                        = { for index, zone in var.zones : zone => index }
  vpc_id                          = aws_vpc.execution.id
  availability_zone               = each.key
  cidr_block                      = cidrsubnet(aws_vpc.execution.cidr_block, 4, each.value)
  map_public_ip_on_launch         = false
  assign_ipv6_address_on_creation = false
}

resource "aws_network_acl" "closed" {
  vpc_id     = aws_vpc.execution.id
  subnet_ids = [for subnet in aws_subnet.execution : subnet.id]
  ingress    = []
  egress     = []
}
resource "aws_route_table" "local_only" {
  vpc_id = aws_vpc.execution.id
  route  = []
}
resource "aws_route_table_association" "execution" {
  for_each       = aws_subnet.execution
  subnet_id      = each.value.id
  route_table_id = aws_route_table.local_only.id
}

output "subnet_count" {
  value = length(aws_subnet.execution)
}
