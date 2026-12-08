# PROWIKI_SECRET_KEY encrypts stored tokens and secrets. Generated once and
# never changed: changing it makes everything already encrypted unreadable.
# Like the database password it never reaches Terraform state.

ephemeral "random_password" "secret_key" {
  length  = 44
  special = false
}

resource "aws_secretsmanager_secret" "secret_key" {
  name        = "${local.name}/secret-key"
  description = "PROWIKI_SECRET_KEY. Never change it."
}

resource "aws_secretsmanager_secret_version" "secret_key" {
  secret_id                = aws_secretsmanager_secret.secret_key.id
  secret_string_wo         = ephemeral.random_password.secret_key.result
  secret_string_wo_version = 1
}
