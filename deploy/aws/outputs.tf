output "url" {
  description = "ProWiki's address."
  value       = local.base_url
}

output "load_balancer_dns_name" {
  description = "Point a CNAME (or Route 53 alias) for domain_name here."
  value       = aws_lb.main.dns_name
}

output "certificate_validation_records" {
  description = "DNS records that validate the certificate, when route53_zone_id is empty."
  value = local.https ? [
    for o in aws_acm_certificate.main[0].domain_validation_options : {
      name  = o.resource_record_name
      type  = o.resource_record_type
      value = o.resource_record_value
    }
  ] : []
}

output "github_variables" {
  description = "Repository variables for .github/workflows/aws-deploy.yml."
  value = {
    AWS_ROLE_ARN    = aws_iam_role.github_deploy.arn
    AWS_REGION      = var.region
    AWS_ECS_CLUSTER = aws_ecs_cluster.main.name
    AWS_ECS_SERVICE = aws_ecs_service.app.name
  }
}

output "github_environment" {
  value = local.github_environment
}

output "log_group" {
  value = aws_cloudwatch_log_group.app.name
}

output "database_endpoint" {
  value = aws_db_instance.main.address
}
