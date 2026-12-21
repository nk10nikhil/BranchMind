# No public IPs or inbound rule for the ALB. An approved private ingress
# architecture and service readiness checks are prerequisites to opening it.
resource "aws_lb" "internal" {
  name                       = local.name
  load_balancer_type         = "application"
  internal                   = true
  subnets                    = [for subnet in aws_subnet.app : subnet.id]
  security_groups            = [aws_security_group.service["alb"].id]
  enable_deletion_protection = true
  enable_waf_fail_open       = false
  drop_invalid_header_fields = true
  desync_mitigation_mode     = "strictest"
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.internal.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-Res-PQ-2025-09"
  certificate_arn   = var.certificate_arn

  default_action {
    type = "fixed-response"
    fixed_response {
      content_type = "text/plain"
      message_body = "Maintenance"
      status_code  = "503"
    }
  }
}

resource "aws_lb_target_group" "app" {
  for_each             = local.ports
  name                 = "${local.name}-${each.key}"
  port                 = each.value
  protocol             = "HTTPS"
  target_type          = "ip"
  vpc_id               = aws_vpc.control.id
  deregistration_delay = 30
  health_check {
    path                = "/readyz"
    protocol            = "HTTPS"
    matcher             = "200"
    interval            = 30
    healthy_threshold   = 2
    unhealthy_threshold = 2
  }
}

# Associate the target groups with the listener for ECS service creation.
# Match only a reserved, noncustomer host. Default traffic gets maintenance.
resource "aws_lb_listener_rule" "sealed" {
  for_each     = local.ports
  listener_arn = aws_lb_listener.https.arn
  priority     = each.key == "api" ? 10 : 20
  condition {
    host_header {
      values = ["${each.key}.disabled.invalid"]
    }
  }
  action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.app[each.key].arn
  }
}
