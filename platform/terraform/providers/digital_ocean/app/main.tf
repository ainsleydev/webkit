#
# DigitalOcean App Platform
# Deploys containerised applications to DigitalOcean App Platform.
#
# Ref: https://registry.terraform.io/providers/digitalocean/digitalocean/latest/docs/resources/app
#

locals {
  # Enable Slack notifications only when both webhook URL and channel name are provided.
  slack_notifications_enabled = var.slack_webhook_url != "" && var.slack_channel_name != ""
}

resource "digitalocean_app" "this" {

  spec {
    name   = var.name
    region = var.region

    dynamic "domain" {
      for_each = var.domains
      content {
        name     = domain.value.name
        type     = domain.value.type
        zone     = lookup(domain.value, "zone", null)
        wildcard = lookup(domain.value, "wildcard", false)
      }
    }

    service {
      name               = var.service_name
      instance_size_slug = var.instance_size_slug
      instance_count     = var.instance_count
      http_port          = var.http_port

      image {
        registry_type        = "GHCR"
        registry             = "ghcr.io"
        repository           = var.repository
        tag                  = var.image_tag
        registry_credentials = "${var.github_config.owner}:${var.github_config.token}"
      }

      health_check {
        http_path             = var.health_check_path
        failure_threshold     = 10
        initial_delay_seconds = 90
        period_seconds        = 5
      }

      alert {
        value    = 80
        operator = "GREATER_THAN"
        window   = "FIVE_MINUTES"
        rule     = "CPU_UTILIZATION"
        disabled = !local.slack_notifications_enabled

        dynamic "destinations" {
          for_each = local.slack_notifications_enabled ? [1] : []
          content {
            slack_webhooks {
              channel = var.slack_channel_name
              url     = var.slack_webhook_url
            }
          }
        }
      }

      alert {
        value    = 80
        operator = "GREATER_THAN"
        window   = "FIVE_MINUTES"
        rule     = "MEM_UTILIZATION"
        disabled = !local.slack_notifications_enabled

        dynamic "destinations" {
          for_each = local.slack_notifications_enabled ? [1] : []
          content {
            slack_webhooks {
              channel = var.slack_channel_name
              url     = var.slack_webhook_url
            }
          }
        }
      }

      alert {
        value    = 3
        operator = "GREATER_THAN"
        window   = "FIVE_MINUTES"
        rule     = "RESTART_COUNT"
        disabled = !local.slack_notifications_enabled

        dynamic "destinations" {
          for_each = local.slack_notifications_enabled ? [1] : []
          content {
            slack_webhooks {
              channel = var.slack_channel_name
              url     = var.slack_webhook_url
            }
          }
        }
      }

      dynamic "env" {
        for_each = [for e in var.envs : e if e.type != "SECRET"]
        content {
          key   = env.value.key
          value = env.value.value
          type  = env.value.type
          # Potential to make this more flexible in the future if needed.
          scope = "RUN_AND_BUILD_TIME"
        }
      }

      # Secrets are write-only because DigitalOcean returns them encrypted, so
      # comparing them with the configured value would drift on every plan.
      # This is an ordered list, so var.envs must arrive in a stable order.
      dynamic "secret_env" {
        for_each = [for e in var.envs : e if e.type == "SECRET"]
        content {
          key      = secret_env.value.key
          value_wo = secret_env.value.value
          # Terraform can't see write-only values change, so the version is
          # derived from the value. It's marked sensitive to keep a fingerprint
          # of the secret out of plans posted to pull requests and Slack.
          value_wo_version = sensitive(parseint(substr(sha256(secret_env.value.value), 0, 7), 16) + 1)
          scope            = "RUN_AND_BUILD_TIME"
        }
      }
    }
  }

  lifecycle {
    # DigitalOcean also returns these encrypted, but the provider has no
    # write-only equivalent. A rotated token has to be set on the app by hand.
    ignore_changes = [spec[0].service[0].image[0].registry_credentials]
  }
}
