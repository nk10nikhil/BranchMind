# This VPC never shares routes with the hostile browser execution VPC.
resource "aws_vpc" "control" {
  cidr_block                       = local.production ? "10.232.0.0/20" : "10.231.0.0/20"
  enable_dns_hostnames             = true
  enable_dns_support               = true
  assign_generated_ipv6_cidr_block = false
  tags                             = { Name = local.name }
}

resource "aws_default_security_group" "closed" {
  vpc_id  = aws_vpc.control.id
  ingress = []
  egress  = []
}

resource "aws_subnet" "app" {
  for_each                = local.zones
  vpc_id                  = aws_vpc.control.id
  availability_zone       = each.key
  cidr_block              = cidrsubnet(aws_vpc.control.cidr_block, 4, each.value)
  map_public_ip_on_launch = false
  tags                    = { Name = "${local.name}-app-${each.key}" }
}
resource "aws_subnet" "db" {
  for_each                = local.zones
  vpc_id                  = aws_vpc.control.id
  availability_zone       = each.key
  cidr_block              = cidrsubnet(aws_vpc.control.cidr_block, 4, each.value + 4)
  map_public_ip_on_launch = false
  tags                    = { Name = "${local.name}-db-${each.key}" }
}
resource "aws_route_table" "private" {
  for_each = toset(["app", "db"])
  vpc_id   = aws_vpc.control.id
  route    = []
}

resource "aws_route_table_association" "app" {
  for_each       = aws_subnet.app
  route_table_id = aws_route_table.private["app"].id
  subnet_id      = each.value.id
}
resource "aws_route_table_association" "db" {
  for_each       = aws_subnet.db
  route_table_id = aws_route_table.private["db"].id
  subnet_id      = each.value.id
}

resource "aws_security_group" "service" {
  for_each    = setunion(local.application, toset(["alb", "db", "endpoints"]))
  name        = "${local.name}-${each.key}"
  description = "BranchMind ${each.key} explicit service edges only"
  vpc_id      = aws_vpc.control.id
}

locals {
  edges = {
    for edge in concat(
      [for service, port in local.ports : { from = "alb", to = service, port = port }],
      [for service in keys(local.db_roles) : { from = service, to = "db", port = 5432 }],
      [for service in local.application : { from = service, to = "endpoints", port = 443 }]
    ) : "${edge.from}-${edge.to}" => edge
  }
}

resource "aws_vpc_security_group_ingress_rule" "edge" {
  for_each                     = local.edges
  security_group_id            = aws_security_group.service[each.value.to].id
  referenced_security_group_id = aws_security_group.service[each.value.from].id
  from_port                    = each.value.port
  to_port                      = each.value.port
  ip_protocol                  = "tcp"
}

resource "aws_vpc_security_group_egress_rule" "edge" {
  for_each                     = local.edges
  security_group_id            = aws_security_group.service[each.value.from].id
  referenced_security_group_id = aws_security_group.service[each.value.to].id
  from_port                    = each.value.port
  to_port                      = each.value.port
  ip_protocol                  = "tcp"
}

# IAM database auth uses signed tokens. No Secrets Manager access from tasks.
# The free S3 gateway only permits layer downloads for regional ECR images.
resource "aws_vpc_endpoint" "layers" {
  vpc_id            = aws_vpc.control.id
  service_name      = "com.amazonaws.${var.region}.s3"
  vpc_endpoint_type = "Gateway"
  route_table_ids   = [aws_route_table.private["app"].id]
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow", Principal = "*", Action = "s3:GetObject"
      Resource = "arn:aws:s3:::prod-${var.region}-starport-layer-bucket/*"
    }]
  })
}

resource "aws_vpc_security_group_egress_rule" "layers" {
  for_each          = local.application
  security_group_id = aws_security_group.service[each.key].id
  prefix_list_id    = aws_vpc_endpoint.layers.prefix_list_id
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
}

resource "aws_vpc_endpoint" "private" {
  for_each            = toset(["ecr.api", "ecr.dkr", "logs"])
  vpc_id              = aws_vpc.control.id
  vpc_endpoint_type   = "Interface"
  service_name        = "com.amazonaws.${var.region}.${each.key}"
  private_dns_enabled = true
  subnet_ids          = [for zone in local.endpoint_zones : aws_subnet.app[zone].id]
  security_group_ids  = [aws_security_group.service["endpoints"].id]
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow", Principal = "*"
      Condition = { ArnEquals = { "aws:PrincipalArn" = [for role in aws_iam_role.execution : role.arn] } }
      Action    = each.key == "logs" ? local.log_actions : concat(["ecr:GetAuthorizationToken"], local.pull_actions)
      Resource  = "*"
    }]
  })
}
