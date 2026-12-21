mock_provider "aws" {
  mock_resource "aws_ecr_repository" {
    override_during = plan
    defaults        = { repository_url = "000000000000.dkr.ecr.us-east-1.amazonaws.com/fixture" }
  }
  mock_resource "aws_db_instance" {
    override_during = plan
    defaults        = { address = "synthetic.invalid", resource_id = "db-TESTFIXTURE" }
  }
}

variables {
  environment     = "staging"
  region          = "us-east-1"
  account_id      = "000000000000"
  zones           = ["us-east-1a", "us-east-1b"]
  certificate_arn = "arn:aws:acm:us-east-1:000000000000:certificate/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
  alarm_topic_arn = "arn:aws:sns:us-east-1:000000000000:synthetic-alerts"
}

run "staging" {
  command = plan
  module {
    source = "../modules/platform"
  }
  assert {
    condition = (
      !aws_db_instance.control.multi_az &&
      aws_db_instance.control.instance_class == "db.t4g.small" &&
      aws_db_instance.control.allocated_storage == 20 &&
      aws_db_instance.control.backup_retention_period == 7 &&
      output.cost_inputs.interface_endpoint_zone_hours_per_hour == 3 &&
      length(aws_ecs_service.service) == 0 &&
      length(aws_ecs_task_definition.service) == 0
    )
    error_message = "Staging defaults changed or services are being registered without pinned artifacts."
  }
  assert {
    condition = (
      aws_db_instance.control.manage_master_user_password &&
      aws_db_instance.control.iam_database_authentication_enabled &&
      aws_db_instance.control.storage_encrypted &&
      aws_db_instance.control.deletion_protection &&
      !aws_db_instance.control.skip_final_snapshot &&
      !aws_db_instance.control.delete_automated_backups &&
      !aws_db_instance.control.publicly_accessible &&
      length(aws_subnet.db) == 2 &&
      length(aws_subnet.app) == 2 &&
      alltrue([for subnet in concat(values(aws_subnet.db), values(aws_subnet.app)) : !subnet.map_public_ip_on_launch]) &&
      alltrue([for route in aws_route_table.private : length(route.route) == 0])
    )
    error_message = "Private database, encryption, backups and private subnets are mandatory."
  }
  assert {
    condition = (
      aws_lb.internal.internal &&
      aws_lb.internal.drop_invalid_header_fields &&
      aws_lb_listener.https.port == 443 &&
      aws_lb_listener.https.protocol == "HTTPS" &&
      aws_lb_listener.https.default_action[0].fixed_response[0].status_code == "503" &&
      alltrue([for group in aws_lb_target_group.app : group.protocol == "HTTPS" && group.health_check[0].path == "/readyz"]) &&
      toset(keys(aws_vpc_security_group_ingress_rule.edge)) == toset(["alb-api", "alb-web", "api-db", "coordinator-db", "web-endpoints", "coordinator-endpoints", "api-endpoints"]) &&
      toset(keys(aws_vpc_security_group_egress_rule.edge)) == toset(keys(aws_vpc_security_group_ingress_rule.edge)) &&
      toset(keys(aws_vpc_endpoint.private)) == toset(["ecr.api", "ecr.dkr", "logs"]) &&
      aws_vpc_endpoint.layers.vpc_endpoint_type == "Gateway"
    )
    error_message = "Maintenance response, TLS or the allowlisted service edges changed."
  }
}

run "production_dark_launch" {
  command = plan
  module {
    source = "../modules/platform"
  }
  variables {
    environment   = "production"
    image_digests = { for key in ["web", "api", "coordinator"] : key => "sha256:${sha256(key)}" }
  }
  assert {
    condition = (
      aws_db_instance.control.multi_az &&
      aws_db_instance.control.instance_class == "db.t4g.medium" &&
      aws_db_instance.control.allocated_storage == 40 &&
      aws_db_instance.control.backup_retention_period == 35 &&
      output.cost_inputs.interface_endpoint_zone_hours_per_hour == 6 &&
      length(aws_cloudwatch_metric_alarm.database) == 3 &&
      alltrue([for alarm in aws_cloudwatch_metric_alarm.database : contains(alarm.alarm_actions, var.alarm_topic_arn)]) &&
      contains(aws_cloudwatch_metric_alarm.target_errors.alarm_actions, var.alarm_topic_arn) &&
      alltrue([for group in aws_cloudwatch_log_group.service : group.retention_in_days == 30])
    )
    error_message = "Production needs protected multi-zone data, endpoint redundancy and alarms."
  }
  assert {
    condition = (
      length(aws_ecs_service.service) == 3 &&
      alltrue([for service in aws_ecs_service.service : service.desired_count == 0 && !service.enable_execute_command && !service.network_configuration[0].assign_public_ip && service.launch_type == "FARGATE"]) &&
      output.cost_inputs.active_tasks == 0 &&
      alltrue([for repo in aws_ecr_repository.service : repo.image_tag_mutability == "IMMUTABLE" && repo.image_scanning_configuration[0].scan_on_push]) &&
      alltrue([for key, def in aws_ecs_task_definition.service :
        jsondecode(def.container_definitions)[0].readonlyRootFilesystem &&
        !jsondecode(def.container_definitions)[0].privileged &&
        jsondecode(def.container_definitions)[0].user == "65532:65532" &&
        endswith(jsondecode(def.container_definitions)[0].image, "@${var.image_digests[key]}")
      ])
    )
    error_message = "Require immutable images, scan on push, non-root execution, zero task starts and no Exec."
  }
  assert {
    condition = (
      toset(keys(aws_iam_role.database)) == toset(["api", "coordinator"]) &&
      length(jsondecode(aws_ecs_task_definition.service["web"].container_definitions)[0].environment) == 1 &&
      jsondecode(aws_iam_role_policy.connect["api"].policy).Statement[0].Resource == "arn:aws:rds-db:us-east-1:000000000000:dbuser:db-TESTFIXTURE/bm_api" &&
      jsondecode(aws_iam_role_policy.connect["coordinator"].policy).Statement[0].Resource == "arn:aws:rds-db:us-east-1:000000000000:dbuser:db-TESTFIXTURE/bm_scheduler"
    )
    error_message = "Do not give web database access or share database principals between services."
  }
}

run "reject_wrong_acm_account" {
  command = plan
  module { source = "../modules/platform" }
  variables {
    certificate_arn = "arn:aws:acm:us-east-1:111111111111:certificate/aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
  }
  expect_failures = [var.certificate_arn]
}
run "reject_wrong_alarm_region" {
  command = plan
  module { source = "../modules/platform" }
  variables {
    alarm_topic_arn = "arn:aws:sns:us-west-2:000000000000:synthetic-alerts"
  }
  expect_failures = [var.alarm_topic_arn]
}
run "reject_one_zone" {
  command = plan
  module { source = "../modules/platform" }
  variables {
    zones = ["us-east-1a"]
  }
  expect_failures = [var.zones]
}
run "reject_tags" {
  command = plan
  module { source = "../modules/platform" }
  variables {
    image_digests = { web = "latest", api = "latest", coordinator = "latest" }
  }
  expect_failures = [var.image_digests]
}
run "reject_missing_image" {
  command = plan
  module { source = "../modules/platform" }
  variables {
    image_digests = { web = "sha256:${sha256("web")}" }
  }
  expect_failures = [var.image_digests]
}
