locals {
  task_trust = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ecs-tasks.amazonaws.com" }
      Condition = {
        ArnLike      = { "aws:SourceArn" = "arn:aws:ecs:${local.region_account}:*" }
        StringEquals = { "aws:SourceAccount" = var.account_id }
      }
    }]
  })
  pull_actions = ["ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer", "ecr:BatchCheckLayerAvailability"]
  log_actions  = ["logs:CreateLogStream", "logs:PutLogEvents"]
}

resource "aws_iam_role" "execution" {
  for_each           = local.application
  name               = "${local.name}-pull-${each.key}"
  assume_role_policy = local.task_trust
}

resource "aws_iam_role_policy" "execution" {
  for_each = local.application
  role     = aws_iam_role.execution[each.key].id
  name     = "PullOneRepositoryAndLog"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
      { Effect = "Allow", Action = local.pull_actions, Resource = aws_ecr_repository.service[each.key].arn },
      { Effect = "Allow", Action = local.log_actions, Resource = "${aws_cloudwatch_log_group.service[each.key].arn}:log-stream:*" }
    ]
  })
}

# No task role for web. API and coordinator have distinct DB principals.
resource "aws_iam_role" "database" {
  for_each           = local.db_roles
  name               = "${local.name}-db-${each.key}"
  assume_role_policy = local.task_trust
}
resource "aws_iam_role_policy" "connect" {
  for_each = local.db_roles
  role     = aws_iam_role.database[each.key].id
  name     = "ConnectOneDatabaseUser"
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "rds-db:connect"
      Resource = "arn:aws:rds-db:${local.region_account}:dbuser:${aws_db_instance.control.resource_id}/${each.value}"
    }]
  })
}
