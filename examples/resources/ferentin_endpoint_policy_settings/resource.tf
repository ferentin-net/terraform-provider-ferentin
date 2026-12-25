# Endpoint posture. Omit device_group_id for the TENANT DEFAULT row that every
# device — including ungrouped ones — resolves through. Set it for a per-group
# override.
#
# NOTE: this resource is an upsert. If posture already exists (e.g. configured
# in the admin console) `terraform apply` ADOPTS the existing row rather than
# failing; `managed_by` still reports the original creator so the adoption shows
# up as drift.
#
# `terraform destroy` on the tenant-default row does NOT delete it and does NOT
# change it — the platform refuses to delete a row every device resolves
# through, so Terraform just stops managing it and the fleet keeps enforcing
# whatever was last applied. That is fail-closed on purpose. To genuinely stand
# enforcement down, apply the permissive posture first, then destroy.
#
# What a local MCP server or tool meets when no MCP policy applies to it is set
# per scope on ferentin_mcp_scope_defaults, which writes the same row.

# The device groups the per-group override targets. Declared here so the snippet stands on
# its own; see ferentin_device_group for the full resource.
resource "ferentin_device_group" "contractors" {
  name   = "contractors"
  source = "manual"
}

# Tenant default: observe and report, enforce nothing. This is the Phase 1
# shadow-AI-visibility posture — tightening is a deliberate act.
resource "ferentin_endpoint_policy_settings" "default" {
  default_destination_action = "allow"

  # Count what MCP `block` rules would deny without denying anything.
  hook_rule_enforcement = "shadow"

  # Deny the shell commands that hand an AI agent a raw credential
  # (`gh auth token`, `security find-generic-password -w`, ...). The platform's
  # default; `report_only` records them instead, for a false positive.
  credential_protection = "enforce"

  # Do not record which sites AI agents ask to open in a browser on people's
  # devices. The platform's default. The platform refuses `on` (409) until every
  # active device in the scope runs an agent that reads the setting.
  browser_destination_recording = "off"

  # Record the hosts that local MCP servers connect to. The platform's default.
  # `off` records none, and gives up the alerts and list suggestions built on it.
  mcp_server_destination_recording = "on"

  # Record the connections of the AI agents this scope allows. The platform's
  # default. It allows and blocks nothing.
  agent_flow_recording = "on"
}

# Contractors get the strict posture: force all AI traffic through an allowlist, and close the network side-channels
# that hide SNI.
resource "ferentin_endpoint_policy_settings" "contractors" {
  device_group_id = ferentin_device_group.contractors.group_id

  # Approved MCP client configs are rewritten to point here: the tenant's MCP
  # gateway on the public edge, https://<tenant-short-name>.mcp.ferentin.net/v1.
  mcp_gateway_url = "https://acme.mcp.ferentin.net/v1"

  # With "block", your destination rules become an allowlist — make sure they
  # cover every sanctioned provider before flipping this.
  default_destination_action = "block"

  ech_strip_enabled  = true
  doh_block_enabled  = true
  quic_block_enabled = true

  # Block unapproved AI agents and every local (stdio) MCP server for this
  # group. Both need the fleet on an agent that implements the control; an
  # older agent keeps its last-known-good policy.
  unapproved_agent_action = "block"
  local_mcp_block_enabled = true

  # Drop port-443 flows to bare public IPs (no hostname to match a rule),
  # except the VPN concentrators reached that way.
  unnamed_flow_block_enabled = true
  unnamed_flow_exempt_cidrs  = ["203.0.113.0/24"]

  # Deny tool calls that match an MCP `block` rule. The platform refuses this
  # (409) until every active device in the group runs an agent that enforces
  # call-time rules; check hookRuleEnforcementCoverage in the console first.
  hook_rule_enforcement = "enforce"
}
