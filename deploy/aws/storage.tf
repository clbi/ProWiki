# S3 bucket for attachments. ProWiki's S3 client signs with an access key, so
# a dedicated IAM user may only use this bucket. Its secret key is stored in
# Secrets Manager and, unavoidably, in Terraform state: keep the state bucket
# private and encrypted (docs/aws.md, step 2).

resource "aws_s3_bucket" "attachments" {
  count         = var.attachments_in_s3 ? 1 : 0
  bucket_prefix = "${local.name}-attachments-"
}

resource "aws_s3_bucket_public_access_block" "attachments" {
  count                   = var.attachments_in_s3 ? 1 : 0
  bucket                  = aws_s3_bucket.attachments[0].id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_versioning" "attachments" {
  count  = var.attachments_in_s3 ? 1 : 0
  bucket = aws_s3_bucket.attachments[0].id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "attachments" {
  count  = var.attachments_in_s3 ? 1 : 0
  bucket = aws_s3_bucket.attachments[0].id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# Deleted or overwritten files can be restored for 30 days.
resource "aws_s3_bucket_lifecycle_configuration" "attachments" {
  count  = var.attachments_in_s3 ? 1 : 0
  bucket = aws_s3_bucket.attachments[0].id
  rule {
    id     = "expire-old-versions"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration {
      noncurrent_days = 30
    }
    abort_incomplete_multipart_upload {
      days_after_initiation = 7
    }
  }
}

resource "aws_iam_user" "attachments" {
  count = var.attachments_in_s3 ? 1 : 0
  name  = "${local.name}-attachments"
}

resource "aws_iam_user_policy" "attachments" {
  count = var.attachments_in_s3 ? 1 : 0
  name  = "attachments-bucket"
  user  = aws_iam_user.attachments[0].name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = "${aws_s3_bucket.attachments[0].arn}/*"
      },
      {
        Effect   = "Allow"
        Action   = ["s3:ListBucket"]
        Resource = aws_s3_bucket.attachments[0].arn
      },
    ]
  })
}

resource "aws_iam_access_key" "attachments" {
  count = var.attachments_in_s3 ? 1 : 0
  user  = aws_iam_user.attachments[0].name
}

resource "aws_secretsmanager_secret" "s3_secret_key" {
  count       = var.attachments_in_s3 ? 1 : 0
  name        = "${local.name}/s3-secret-access-key"
  description = "PROWIKI_S3_SECRET_ACCESS_KEY"
}

resource "aws_secretsmanager_secret_version" "s3_secret_key" {
  count         = var.attachments_in_s3 ? 1 : 0
  secret_id     = aws_secretsmanager_secret.s3_secret_key[0].id
  secret_string = aws_iam_access_key.attachments[0].secret
}
