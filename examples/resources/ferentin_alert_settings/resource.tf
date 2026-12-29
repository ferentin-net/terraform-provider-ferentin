data "ferentin_slack_workspace" "main" {
  domain = "acme"
}

# Send alerts to two Slack channels and one address, and spend alerts to the
# finance channel only. `channels` and `tell_administrators` need a tenant
# administrator: a service account may set only the other two.
resource "ferentin_alert_settings" "this" {
  channels = {
    slack = [
      { workspace_id = data.ferentin_slack_workspace.main.id, channel = "#ai-alerts" },
      { workspace_id = data.ferentin_slack_workspace.main.id, channel = "#finance" },
    ]
    email_addresses = ["ai-platform@acme.com"]
  }

  # Alerts not listed here stay as they are in the console.
  deliveries = {
    "llm.usage_limit" = "RIGHT_AWAY"
    "spend.new_model" = "INBOX"
    "spend.drift"     = "OFF"
  }

  source_channels = {
    spend = { workspace_id = data.ferentin_slack_workspace.main.id, channel = "#finance" }
  }

  # The channels are enough: do not also message every administrator.
  tell_administrators = false
}
