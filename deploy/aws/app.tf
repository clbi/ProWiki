# ECS on Fargate: one task behind the load balancer. GitHub Actions deploys new
# images by registering a new task definition revision (see
# .github/workflows/aws-deploy.yml), so Terraform does not reset the service's
# task definition. After changing settings here, run that workflow once to roll
# them out.

locals {
  base_url  = local.https ? "https://${var.domain_name}" : "http://${aws_lb.main.dns_name}"
  use_entra = var.entra_tenant_id != "" && var.entra_client_id != ""

  plain_env = merge(
    {
      PROWIKI_BASE_URL   = local.base_url
      PROWIKI_HTTP_ADDR  = ":8080"
      PROWIKI_LOG_FORMAT = "json"
    },
    var.bootstrap_admin_email != "" ? { PROWIKI_BOOTSTRAP_ADMIN_EMAIL = var.bootstrap_admin_email } : {},
    var.attachments_in_s3 ? {
      PROWIKI_ATTACHMENT_STORAGE = "s3"
      PROWIKI_S3_BUCKET          = aws_s3_bucket.attachments[0].bucket
      PROWIKI_S3_REGION          = var.region
      PROWIKI_S3_ACCESS_KEY_ID   = aws_iam_access_key.attachments[0].id
    } : {},
    local.use_entra ? {
      PROWIKI_OIDC_PROVIDERS       = "entra"
      PROWIKI_OIDC_ENTRA_TYPE      = "entra"
      PROWIKI_OIDC_ENTRA_NAME      = "Microsoft"
      PROWIKI_OIDC_ENTRA_TENANT_ID = var.entra_tenant_id
      PROWIKI_OIDC_ENTRA_CLIENT_ID = var.entra_client_id
    } : {},
    var.extra_env,
  )

  secret_env = merge(
    {
      PROWIKI_DATABASE_URL = aws_secretsmanager_secret.database_url.arn
      PROWIKI_SECRET_KEY   = aws_secretsmanager_secret.secret_key.arn
    },
    var.attachments_in_s3 ? { PROWIKI_S3_SECRET_ACCESS_KEY = aws_secretsmanager_secret.s3_secret_key[0].arn } : {},
    local.use_entra ? { PROWIKI_OIDC_ENTRA_CLIENT_SECRET = var.entra_client_secret_arn } : {},
    var.extra_secret_env,
  )
}

resource "aws_cloudwatch_log_group" "app" {
  name              = "/ecs/${local.name}"
  retention_in_days = var.log_retention_days
}

resource "aws_ecs_cluster" "main" {
  name = local.name
  setting {
    name  = "containerInsights"
    value = "disabled"
  }
}

# ---- IAM -----------------------------------------------------------------

data "aws_iam_policy_document" "ecs_tasks_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

# Used by ECS to pull the image, write logs and read the secrets.
resource "aws_iam_role" "execution" {
  name               = "${local.name}-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

resource "aws_iam_role_policy_attachment" "execution" {
  role       = aws_iam_role.execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

resource "aws_iam_role_policy" "execution_secrets" {
  name = "read-prowiki-secrets"
  role = aws_iam_role.execution.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["secretsmanager:GetSecretValue"]
      Resource = distinct(values(local.secret_env))
    }]
  })
}

# The task's own role. ProWiki needs no AWS API access today (S3 uses an
# access key), but Bedrock for the AI assistant would be granted here.
resource "aws_iam_role" "task" {
  name               = "${local.name}-task"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

# ---- Task and service ----------------------------------------------------

resource "aws_ecs_task_definition" "app" {
  family                   = local.name
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.cpu
  memory                   = var.memory
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64"
  }

  container_definitions = jsonencode([{
    name         = "prowiki"
    image        = "${var.image}:${var.image_tag}"
    essential    = true
    portMappings = [{ containerPort = 8080, protocol = "tcp" }]
    environment  = [for k, v in local.plain_env : { name = k, value = v }]
    secrets      = [for k, v in local.secret_env : { name = k, valueFrom = v }]
    stopTimeout  = 30
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = aws_cloudwatch_log_group.app.name
        awslogs-region        = var.region
        awslogs-stream-prefix = "prowiki"
      }
    }
  }])
}

resource "aws_ecs_service" "app" {
  name            = local.name
  cluster         = aws_ecs_cluster.main.id
  task_definition = aws_ecs_task_definition.app.arn
  desired_count   = var.desired_count
  launch_type     = "FARGATE"

  health_check_grace_period_seconds  = 120
  deployment_minimum_healthy_percent = 0
  deployment_maximum_percent         = 200

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  network_configuration {
    subnets          = var.nat_gateway ? aws_subnet.private[*].id : aws_subnet.public[*].id
    security_groups  = [aws_security_group.app.id]
    assign_public_ip = !var.nat_gateway
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.app.arn
    container_name   = "prowiki"
    container_port   = 8080
  }

  lifecycle {
    ignore_changes = [task_definition]
  }

  depends_on = [aws_lb_listener.http, aws_db_instance.main]
}
