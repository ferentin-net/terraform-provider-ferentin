variable "lusha_server_id" {
  type        = string
  description = "UUID of the MCP server connection to cap. In a real config this is `ferentin_mcp_server.<name>.server_id`."
}

# Each developer-tier user gets 1M tokens a day and 20M a month. Administrators
# hear when someone reaches 75% and 100% of the day's tokens.
resource "ferentin_usage_policy" "developer_tokens" {
  name     = "developer-tokens"
  priority = 100
  scope    = "USER"

  token_limits = {
    tokens_per_day   = 1000000
    tokens_per_month = 20000000
  }

  alert_config = {
    enabled    = true
    thresholds = [75, 100]
  }

  criteria = [{
    operator = "AND"
    conditions = [{
      field    = "jwt.custom_claims.tier"
      operator = "equals"
      value    = jsonencode("developer")
    }]
  }]
}

# One $3,000 monthly budget for model calls and metered MCP tool calls together,
# resetting on the 15th. MONITOR records what would pass it without refusing.
resource "ferentin_usage_policy" "tenant_spend" {
  name              = "tenant-spend"
  priority          = 200
  scope             = "SHARED"
  action            = "MONITOR"
  cost_traffic      = "both"
  period_anchor_day = 15

  cost_limits = {
    cost_per_month = 3000
  }
}

# At most 500 provider credits a day on one MCP server, enforced at the cloud gateway.
resource "ferentin_usage_policy" "lusha_credits" {
  name     = "lusha-credits"
  priority = 50
  scope    = "MCP_INSTANCE"

  unit_limits = {
    mcp_instance_id = var.lusha_server_id
    pool            = "credits"
    units_per_day   = 500
  }

  edge_targets = {
    public_edge = true
  }
}
