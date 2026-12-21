output "repositories" {
  description = "Private service image destinations for an approved release builder."
  value       = { for service, repo in aws_ecr_repository.service : service => repo.repository_url }
}

output "private_load_balancer" {
  description = "Internal DNS only. No ingress until the security and release gates are met."
  value       = aws_lb.internal.dns_name
}

output "cost_inputs" {
  description = "Sizing parameters for review before any approved apply."
  value = {
    database_class                         = aws_db_instance.control.instance_class
    database_gib                           = aws_db_instance.control.allocated_storage
    multi_az                               = aws_db_instance.control.multi_az
    backup_days                            = aws_db_instance.control.backup_retention_period
    interface_endpoint_zone_hours_per_hour = length(local.endpoint_zones) * length(aws_vpc_endpoint.private)
    active_tasks                           = sum(concat([0], [for service in aws_ecs_service.service : service.desired_count]))
  }
}
