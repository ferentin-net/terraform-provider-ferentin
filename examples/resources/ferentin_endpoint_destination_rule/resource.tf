# Endpoint destination rules govern AI traffic on managed devices. They are
# evaluated on-device, FIRST MATCH WINS by ascending priority — so priority is
# policy semantics, not cosmetics.

# The device groups these rules target. Declared here so the snippet stands on
# its own; see ferentin_device_group for the full resource.
resource "ferentin_device_group" "contractors" {
  name   = "contractors"
  source = "manual"
}

resource "ferentin_device_group" "engineering" {
  name   = "engineering"
  source = "manual"
}

# 1. Block ChatGPT outright for contractors, and only for the ChatGPT desktop
#    app (a browser hitting the same host is a different code identity).
#
#    catalog_slug names an entry of the endpoint AI catalog: "chatgpt", not the
#    LLM provider slug "openai", which would match nothing here.
resource "ferentin_endpoint_destination_rule" "block_chatgpt_for_contractors" {
  name        = "block-chatgpt-contractors"
  description = "Contractors may not use the ChatGPT desktop app"
  priority    = 10

  destination_kind = "ai_provider"
  catalog_slug     = "chatgpt"
  action           = "block"

  # The app downloaded from OpenAI is com.openai.codex. The Mac App Store build
  # and ChatGPT Classic are com.openai.chat.
  app_bundle_ids   = ["com.openai.codex", "com.openai.chat"]
  device_group_ids = [ferentin_device_group.contractors.group_id]
}

# 2. Allow engineering's Claude Desktop app to reach Anthropic. Scoped by
#    bundle id, so a browser or script hitting the same hosts does not match.
#    (Destination rules allow or block; `steer` is not available on them yet.
#    Only MCP traffic is steered today, with ferentin_mcp_route.)
resource "ferentin_endpoint_destination_rule" "allow_claude_for_engineering" {
  name     = "allow-claude-engineering"
  priority = 20

  destination_kind = "ai_provider"
  catalog_slug     = "claude-ai"
  action           = "allow"

  app_bundle_ids   = ["com.anthropic.claudefordesktop"]
  device_group_ids = [ferentin_device_group.engineering.group_id]
}

# 3. Block an explicit host list fleet-wide. No device_group_ids means EVERY
#    device in the tenant, including ungrouped ones.
resource "ferentin_endpoint_destination_rule" "block_unsanctioned_hosts" {
  name     = "block-unsanctioned-hosts"
  priority = 100

  destination_kind  = "host"
  destination_hosts = ["api.unsanctioned-ai.example", ".shadow-llm.example"]
  action            = "block"
}

# 4. Scope a rule to a POPULATION with criteria. Criteria narrow a rule: this
#    allow applies only to devices in the engineering group AND signed in as a
#    user whose department claim is legal or compliance. Omitting `criteria`
#    would make the allow apply to every user on those devices.
#
#    Criteria groups combine via `criteria_combinator`; conditions inside a
#    group combine via that group's own `operator`.
#
#    NOTE: the endpoint agent ships criteria in the policy bundle but does not
#    evaluate them until the on-device user principal lands (platform#2014), so
#    a criteria-scoped rule is inert on the fleet today — fail-closed for allow
#    and steer, but a criteria-scoped `block` does not block.
resource "ferentin_endpoint_destination_rule" "allow_chatgpt_for_legal" {
  name        = "allow-chatgpt-legal"
  description = "Legal and compliance may use ChatGPT; everyone else falls through"
  priority    = 5

  destination_kind = "ai_provider"
  catalog_slug     = "chatgpt"
  action           = "allow"

  device_group_ids    = [ferentin_device_group.engineering.group_id]
  criteria_combinator = "OR"

  criteria = [
    {
      operator = "AND"
      conditions = [{
        field      = "department"
        operator   = "in"
        value      = jsonencode(["legal", "compliance"])
        value_type = "array"
      }]
    },
    {
      operator = "AND"
      conditions = [{
        # email always ignores case, so this needs no case_sensitive = false.
        field    = "email"
        operator = "ends_with"
        value    = jsonencode("@legal.example.com")
      }]
    },
  ]
}

# 5. Allow Claude Desktop only on devices that report compliant (SIP enabled,
#    full boot security, content filter attached). A device whose posture is
#    unknown counts as not compliant, so it falls through to later rules.
#
#    A condition set in the admin console must be written here too: plan fails
#    when the rule has one and the config omits it, since removing it widens
#    the rule. `require_compliant = false` removes it.
resource "ferentin_endpoint_destination_rule" "allow_claude_on_compliant_devices" {
  name     = "allow-claude-compliant"
  priority = 15

  destination_kind = "ai_provider"
  catalog_slug     = "claude-ai"
  action           = "allow"

  app_bundle_ids   = ["com.anthropic.claudefordesktop"]
  device_group_ids = [ferentin_device_group.engineering.group_id]

  posture_predicate = {
    require_compliant = true
  }
}

# 6. Block some of an agent's hosts, not all of them. catalog_roles narrows an
#    ai_provider rule to the catalog host roles named: here the proxy that
#    carries claude.ai connector MCP around the gateway, while Claude Code's
#    model API, sign-in and updater keep working.
resource "ferentin_endpoint_destination_rule" "block_claude_code_connector_proxy" {
  name     = "block-claude-code-connector-proxy"
  priority = 40

  destination_kind = "ai_provider"
  catalog_slug     = "claude-code"
  catalog_roles    = ["mcp_proxy"]
  action           = "block"
}

# 7. Block LLM routers. A router resells many vendors' models behind one key, so
#    a tool pointed at one passes every rule that names a vendor's hosts. Each
#    has its own catalog entry. Some serve their website on the same host, which
#    the block covers too (openrouter.ai, for one).
resource "ferentin_endpoint_destination_rule" "block_llm_routers" {
  for_each = toset(["openrouter", "requesty", "vercel-ai-gateway"])

  name     = "block-router-${each.key}"
  priority = 50

  destination_kind = "ai_provider"
  catalog_slug     = each.key
  catalog_roles    = ["model_api"]
  action           = "block"
}

# 8. Block personal Antigravity plans. The app, the IDE and the CLI share these
#    hosts, so one rule covers all three. Gemini Team plans and Google Workspace
#    pay-as-you-go use them too: write this rule only if your organization uses
#    Gemini Enterprise or Google Cloud project billing exclusively.
resource "ferentin_endpoint_destination_rule" "block_personal_antigravity" {
  name     = "block-personal-antigravity"
  priority = 60

  destination_kind = "ai_provider"
  catalog_slug     = "antigravity"
  catalog_roles    = ["model_api_personal"]
  action           = "block"
}
