resource "aws_ecs_cluster" "control" {
  name = local.name
}

resource "aws_ecr_repository" "service" {
  for_each             = local.application
  name                 = "${local.name}/${each.key}"
  image_tag_mutability = "IMMUTABLE"
  force_delete         = false
  image_scanning_configuration {
    scan_on_push = true
  }
  encryption_configuration {
    encryption_type = "AES256"
  }
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_ecs_task_definition" "service" {
  for_each                 = var.image_digests
  family                   = "${local.name}-${each.key}"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.execution[each.key].arn
  task_role_arn            = each.key == "web" ? null : aws_iam_role.database[each.key].arn
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64"
  }
  container_definitions = jsonencode([{
    name                   = each.key
    image                  = "${aws_ecr_repository.service[each.key].repository_url}@${each.value}"
    user                   = "65532:65532"
    readonlyRootFilesystem = true
    privileged             = false
    essential              = true
    stopTimeout            = 45
    linuxParameters        = { capabilities = { drop = ["ALL"] } }
    environment = concat(
      [{ name = "BM_ENV", value = var.environment }],
      each.key == "web" ? [] : [
        { name = "PGHOST", value = aws_db_instance.control.address },
        { name = "PGDATABASE", value = aws_db_instance.control.db_name },
        { name = "PGUSER", value = local.db_roles[each.key] },
        { name = "PGSSLMODE", value = "verify-full" }
      ]
    )
    portMappings = each.key == "coordinator" ? [] : [{ containerPort = local.ports[each.key], protocol = "tcp" }]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.service[each.key].name
        awslogs-region        = var.region
        awslogs-stream-prefix = each.key
      }
    }
  }])
}

resource "aws_ecs_service" "service" {
  for_each         = var.image_digests
  name             = each.key
  cluster          = aws_ecs_cluster.control.arn
  task_definition  = aws_ecs_task_definition.service[each.key].arn
  launch_type      = "FARGATE"
  platform_version = "1.4.0"
  # No switch can start tasks. Hosted identity, TLS and database access
  # are deliberately unsupported by the local-only application.
  desired_count          = 0
  enable_execute_command = false
  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }
  network_configuration {
    assign_public_ip = false
    subnets          = [for subnet in aws_subnet.app : subnet.id]
    security_groups  = [aws_security_group.service[each.key].id]
  }
  dynamic "load_balancer" {
    for_each = each.key == "coordinator" ? [] : [each.key]
    content {
      target_group_arn = aws_lb_target_group.app[load_balancer.value].arn
      container_name   = load_balancer.value
      container_port   = local.ports[load_balancer.value]
    }
  }
  depends_on = [aws_lb_listener_rule.sealed, aws_iam_role_policy.execution, aws_iam_role_policy.connect]
}
