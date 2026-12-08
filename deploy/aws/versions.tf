terraform {
  # 1.11+ for write-only arguments: the database password and
  # PROWIKI_SECRET_KEY are generated ephemerally and never stored in state.
  required_version = ">= 1.11"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.7"
    }
  }

  # State in S3 with native locking. Fill in backend.hcl (see
  # backend.hcl.example) and run: terraform init -backend-config=backend.hcl
  backend "s3" {}
}

provider "aws" {
  region = var.region

  default_tags {
    tags = merge({
      application = "prowiki"
      environment = var.environment
    }, var.tags)
  }
}
