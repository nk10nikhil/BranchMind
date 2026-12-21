resource "aws_db_subnet_group" "db" {
  name       = local.name
  subnet_ids = [for subnet in aws_subnet.db : subnet.id]
}

resource "aws_db_parameter_group" "postgres" {
  name   = "${local.name}-pg18"
  family = "postgres18"
  parameter {
    name         = "rds.force_ssl"
    value        = "1"
    apply_method = "pending-reboot"
  }
  parameter {
    name  = "log_statement"
    value = "none"
  }
  parameter {
    name  = "log_min_error_statement"
    value = "panic"
  }
}

resource "aws_db_instance" "control" {
  identifier                          = local.name
  engine                              = "postgres"
  engine_version                      = "18.7"
  instance_class                      = local.production ? "db.t4g.medium" : "db.t4g.small"
  db_name                             = "branchmind"
  username                            = "bm_provisioner"
  manage_master_user_password         = true
  iam_database_authentication_enabled = true
  publicly_accessible                 = false
  db_subnet_group_name                = aws_db_subnet_group.db.name
  parameter_group_name                = aws_db_parameter_group.postgres.name
  vpc_security_group_ids              = [aws_security_group.service["db"].id]
  multi_az                            = local.production
  storage_encrypted                   = true
  storage_type                        = "gp3"
  allocated_storage                   = local.production ? 40 : 20
  backup_retention_period             = local.production ? 35 : 7
  backup_window                       = "01:00-02:00"
  maintenance_window                  = "sun:03:00-sun:04:00"
  auto_minor_version_upgrade          = false
  allow_major_version_upgrade         = false
  copy_tags_to_snapshot               = true
  deletion_protection                 = true
  delete_automated_backups            = false
  skip_final_snapshot                 = false
  final_snapshot_identifier           = "${local.name}-final"
  lifecycle {
    prevent_destroy = true
  }
}
