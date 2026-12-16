#
# B2 Bucket
# Creates a Backblaze B2 bucket for object storage.
#
# Ref: https://registry.terraform.io/providers/Backblaze/b2/latest/docs/resources/bucket
#
resource "b2_bucket" "this" {
  bucket_name = var.bucket_name
  bucket_type = var.acl

  # Encrypt files at rest with Backblaze-managed keys (free and transparent
  # to clients). Declared here so applies don't turn it off when it was
  # enabled outside Terraform.
  default_server_side_encryption {
    mode      = "SSE-B2"
    algorithm = "AES256"
  }

  dynamic "lifecycle_rules" {
    for_each = var.lifecycle_rule_file_name_prefix != null ? [1] : []
    content {
      days_from_hiding_to_deleting  = var.days_from_hiding_to_deleting
      days_from_uploading_to_hiding = var.days_from_uploading_to_hiding
      file_name_prefix              = var.lifecycle_rule_file_name_prefix
    }
  }
}
