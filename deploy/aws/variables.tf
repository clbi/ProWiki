# ---- Naming --------------------------------------------------------------

variable "region" {
  description = "AWS region."
  type        = string
  default     = "eu-north-1"
}

variable "name_prefix" {
  description = "Short name used in every resource name."
  type        = string
  default     = "prowiki"
}

variable "environment" {
  description = "Environment name, e.g. prod or test."
  type        = string
  default     = "prod"
}

variable "tags" {
  description = "Extra tags for every resource."
  type        = map(string)
  default     = {}
}

# ---- Application ---------------------------------------------------------

variable "image" {
  description = "Container image without tag."
  type        = string
  default     = "ghcr.io/clbi/prowiki"
}

variable "image_tag" {
  description = "Image tag for the first deploy. Later deploys come from GitHub Actions, which Terraform then leaves alone."
  type        = string
  default     = "main"
}

variable "cpu" {
  description = "Fargate CPU units per task (256 = 0.25 vCPU)."
  type        = number
  default     = 512
}

variable "memory" {
  description = "Fargate memory per task in MiB; must fit the CPU size."
  type        = number
  default     = 1024
}

variable "desired_count" {
  description = "Running tasks. Real-time co-editing keeps rooms in one process, so keep 1 unless you accept that editors of the same page may land on different tasks."
  type        = number
  default     = 1
}

variable "bootstrap_admin_email" {
  description = "Email of the first superadmin (PROWIKI_BOOTSTRAP_ADMIN_EMAIL). With local accounts the one-time password link is in the logs."
  type        = string
  default     = ""
}

variable "extra_env" {
  description = "Extra plain environment variables, e.g. { PROWIKI_DIGEST_HOUR = \"7\" }."
  type        = map(string)
  default     = {}
}

variable "extra_secret_env" {
  description = "Extra environment variables from Secrets Manager: { PROWIKI_SMTP_PASSWORD = \"<secret ARN>\" }."
  type        = map(string)
  default     = {}
}

# ---- Sign-in -------------------------------------------------------------

variable "entra_tenant_id" {
  description = "Entra ID tenant id for OIDC sign-in. Empty to set up sign-in in the app instead."
  type        = string
  default     = ""
}

variable "entra_client_id" {
  description = "Entra ID application (client) id."
  type        = string
  default     = ""
}

variable "entra_client_secret_arn" {
  description = "ARN of a Secrets Manager secret holding the Entra client secret."
  type        = string
  default     = ""
}

# ---- Database ------------------------------------------------------------

variable "postgres_version" {
  description = "PostgreSQL major version."
  type        = string
  default     = "16"
}

variable "db_instance_class" {
  description = "RDS instance class, e.g. db.t4g.micro, db.t4g.small or db.m7g.large."
  type        = string
  default     = "db.t4g.micro"
}

variable "db_storage_gb" {
  description = "Allocated gp3 storage in GB; grows automatically up to db_max_storage_gb."
  type        = number
  default     = 20
}

variable "db_max_storage_gb" {
  description = "Upper limit for storage autoscaling."
  type        = number
  default     = 100
}

variable "db_multi_az" {
  description = "Standby in a second availability zone. Doubles the database cost."
  type        = bool
  default     = false
}

variable "db_backup_retention_days" {
  description = "Days of automated backups and point-in-time recovery (1-35)."
  type        = number
  default     = 7
}

variable "db_password_version" {
  description = "Increase to generate a new database password (written to RDS and Secrets Manager in the same apply)."
  type        = number
  default     = 1
}

variable "db_deletion_protection" {
  description = "Refuse to delete the database. Turn off only to tear down a test environment."
  type        = bool
  default     = true
}

# ---- Network -------------------------------------------------------------

variable "vpc_cidr" {
  description = "Address space of the VPC."
  type        = string
  default     = "10.50.0.0/16"
}

variable "nat_gateway" {
  description = "Run tasks in private subnets behind a NAT gateway (about 35 USD a month). Without it, tasks run in public subnets with a public IP, but their security group only admits the load balancer."
  type        = bool
  default     = false
}

# ---- Domain --------------------------------------------------------------

variable "domain_name" {
  description = "Host name, e.g. wiki.example.com. Empty serves plain HTTP on the load balancer's own name (test only)."
  type        = string
  default     = ""
}

variable "route53_zone_id" {
  description = "Route 53 hosted zone for domain_name. When set, Terraform creates the certificate validation and alias records; otherwise create them yourself (see outputs)."
  type        = string
  default     = ""
}

# ---- Attachments ---------------------------------------------------------

variable "attachments_in_s3" {
  description = "Store attachments in an S3 bucket (PROWIKI_S3_*)."
  type        = bool
  default     = true
}

# ---- Monitoring ----------------------------------------------------------

variable "log_retention_days" {
  description = "CloudWatch log retention."
  type        = number
  default     = 30
}

variable "alert_email" {
  description = "Email that gets an alarm when ProWiki has no healthy task. Empty for no alarm."
  type        = string
  default     = ""
}

# ---- GitHub --------------------------------------------------------------

variable "github_repository" {
  description = "Repository allowed to deploy, as owner/name."
  type        = string
  default     = "clbi/ProWiki"
}

variable "github_environment" {
  description = "GitHub environment the deploy job runs in; the role trusts only that environment. Default aws-<environment>."
  type        = string
  default     = ""
}

variable "create_github_oidc_provider" {
  description = "Create the GitHub OIDC identity provider. Set false if the AWS account already has one."
  type        = bool
  default     = true
}
