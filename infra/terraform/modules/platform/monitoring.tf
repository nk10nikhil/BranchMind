resource "aws_cloudwatch_log_group" "service" {
  for_each          = local.application
  name              = "/branchmind/${var.environment}/${each.key}"
  retention_in_days = local.production ? 30 : 7
}

locals {
  alarms = {
    db_cpu = {
      metric    = "CPUUtilization"
      statistic = "Average"
      operator  = "GreaterThanThreshold"
      threshold = 85
      message   = "Check active queries, pool saturation and burst credits."
    }
    db_storage = {
      metric    = "FreeStorageSpace"
      statistic = "Minimum"
      operator  = "LessThanThreshold"
      threshold = aws_db_instance.control.allocated_storage * 0.2 * 1024 * 1024 * 1024
      message   = "Check WAL, retention and database growth. Block further intake if necessary."
    }
    db_memory = {
      metric    = "FreeableMemory"
      statistic = "Minimum"
      operator  = "LessThanThreshold"
      threshold = 256 * 1024 * 1024
      message   = "Check memory pressure, connection limits and IAM authentication overhead."
    }
  }
}
resource "aws_cloudwatch_metric_alarm" "database" {
  for_each            = local.alarms
  alarm_name          = "${local.name}-${each.key}"
  alarm_description   = "SRE P2. ${each.value.message}"
  namespace           = "AWS/RDS"
  metric_name         = each.value.metric
  dimensions          = { DBInstanceIdentifier = aws_db_instance.control.identifier }
  statistic           = each.value.statistic
  comparison_operator = each.value.operator
  threshold           = each.value.threshold
  evaluation_periods  = 3
  period              = 300
  treat_missing_data  = "breaching"
  alarm_actions       = [var.alarm_topic_arn]
  ok_actions          = [var.alarm_topic_arn]
}

resource "aws_cloudwatch_metric_alarm" "target_errors" {
  alarm_name          = "${local.name}-target-errors"
  alarm_description   = "SRE P2. Inspect affected service logs and deployment events before promotion."
  namespace           = "AWS/ApplicationELB"
  metric_name         = "HTTPCode_Target_5XX_Count"
  dimensions          = { LoadBalancer = aws_lb.internal.arn_suffix }
  statistic           = "Sum"
  comparison_operator = "GreaterThanOrEqualToThreshold"
  threshold           = 5
  evaluation_periods  = 2
  period              = 60
  treat_missing_data  = "notBreaching"
  alarm_actions       = [var.alarm_topic_arn]
  ok_actions          = [var.alarm_topic_arn]
}

resource "aws_cloudwatch_dashboard" "control" {
  dashboard_name = local.name
  dashboard_body = jsonencode({
    widgets = [
      for i, chart in [
        {
          title = "RDS CPU and memory pressure"
          metrics = [
            ["AWS/RDS", "CPUUtilization", "DBInstanceIdentifier", aws_db_instance.control.identifier],
            ["AWS/RDS", "FreeableMemory", "DBInstanceIdentifier", aws_db_instance.control.identifier, { yAxis = "right", stat = "Minimum" }]
          ]
        },
        {
          title = "Database connections and free storage"
          metrics = [
            ["AWS/RDS", "DatabaseConnections", "DBInstanceIdentifier", aws_db_instance.control.identifier, { stat = "Maximum" }],
            ["AWS/RDS", "FreeStorageSpace", "DBInstanceIdentifier", aws_db_instance.control.identifier, { yAxis = "right", stat = "Minimum" }]
          ]
        },
        {
          title = "Target latency and server errors"
          metrics = [
            ["AWS/ApplicationELB", "TargetResponseTime", "LoadBalancer", aws_lb.internal.arn_suffix, { stat = "p95" }],
            ["AWS/ApplicationELB", "HTTPCode_Target_5XX_Count", "LoadBalancer", aws_lb.internal.arn_suffix, { yAxis = "right", stat = "Sum" }]
          ]
        },
        {
          title = "ALB demand and rejected requests"
          metrics = [
            ["AWS/ApplicationELB", "RequestCount", "LoadBalancer", aws_lb.internal.arn_suffix, { stat = "Sum" }],
            ["AWS/ApplicationELB", "RejectedConnectionCount", "LoadBalancer", aws_lb.internal.arn_suffix, { stat = "Sum" }]
          ]
        }
        ] : {
        type = "metric", x = (i % 2) * 12, y = floor(i / 2) * 6, width = 12, height = 6,
        properties = {
          region  = var.region, title = chart.title, view = "timeSeries",
          metrics = chart.metrics, period = 300, stat = "Average"
        }
      }
    ]
  })
}
