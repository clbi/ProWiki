# Production settings. Copy for more environments (test.tfvars with
# environment = "test", and its own state key in backend.hcl).
# Every variable and its default is described in variables.tf.

environment           = "prod"
region                = "eu-north-1"
bootstrap_admin_email = "admin@example.com"

# Small profile (about 10-50 users). Medium profile in docs/aws.md:
#   cpu = 1024, memory = 2048, db_instance_class = "db.m7g.large",
#   db_storage_gb = 100, db_backup_retention_days = 14, nat_gateway = true
cpu               = 512
memory            = 1024
db_instance_class = "db.t4g.micro"
db_storage_gb     = 20
nat_gateway       = false

# Custom domain with a free ACM certificate. Empty = plain HTTP (test only).
domain_name     = ""
route53_zone_id = ""

# Entra ID sign-in; or leave empty and set it up in the app.
entra_tenant_id         = ""
entra_client_id         = ""
entra_client_secret_arn = ""

alert_email = ""
