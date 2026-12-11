# Print an `import` block for every endpoint object Terraform does not manage
# yet: device groups, destination rules, tool call rules, posture rows, MCP
# scope defaults, AI-agent decisions, local MCP servers, MCP policies and MCP
# routes.
#
# Endpoint MCP rules that allow, block or steer an MCP server are not imported:
# ferentin_endpoint_mcp_rule authors call-time tool rules only. They are listed
# in `mcp_server_rules`, to rewrite as ferentin_mcp_policy targets or a
# ferentin_mcp_route.
#
#   terraform init
#   terraform apply                       # reads only; writes nothing to the tenant
#   terraform output -raw import_blocks > ../my-endpoint-policy/imports.tf
#
# Then, in the configuration that will own the policy:
#
#   terraform plan -generate-config-out=generated.tf
#
# The generated blocks copy what the platform holds, so the plan reads
# "N to import, 0 to change". See the "Bring an existing endpoint policy under
# Terraform" guide for tidying them up.

terraform {
  required_version = ">= 1.11.1"

  required_providers {
    ferentin = {
      source  = "ferentin-net/ferentin"
      version = "~> 0.1"
    }
  }
}

provider "ferentin" {
  # endpoint + tenant_id auto-default. See the root README for auth options.
  # Reading needs `policy:rw` (rules, posture, MCP policies and routes) and
  # `devices:groups:rw` (groups).
  profile = var.profile
}

data "ferentin_device_groups" "all" {}
data "ferentin_endpoint_destination_rules" "all" {}
data "ferentin_endpoint_mcp_rules" "all" {}
data "ferentin_endpoint_policy_settings_scopes" "all" {}
data "ferentin_endpoint_agent_approvals" "all" {}
data "ferentin_mcp_local_servers" "all" {}
data "ferentin_mcp_policies" "all" {}
data "ferentin_mcp_routes" "all" {}
data "ferentin_mcp_scope_defaults_scopes" "all" {}

locals {
  # Resource names: the object's name, lowercased, non-alphanumerics folded to
  # "_", plus the first 8 characters of its ID so two objects with similar
  # names cannot collide. Rename them before the first apply.
  label = {
    for o in concat(
      [for g in data.ferentin_device_groups.all.groups : { id = g.group_id, name = g.name }],
      [for r in data.ferentin_endpoint_destination_rules.all.rules : { id = r.rule_id, name = r.name }],
      [for r in data.ferentin_endpoint_mcp_rules.all.rules : { id = r.rule_id, name = r.name }],
      [for s in data.ferentin_mcp_local_servers.all.servers : { id = s.server_id, name = s.display_name }],
      [for p in data.ferentin_mcp_policies.all.policies : { id = p.policy_id, name = p.name }],
      [for r in data.ferentin_mcp_routes.all.routes : { id = r.route_id, name = r.name }],
    ) : o.id => "${trim(replace(lower(o.name), "/[^a-z0-9]+/", "_"), "_")}_${substr(o.id, 0, 8)}"
  }

  adopt = toset(var.adopt_managed_by)

  # Endpoint MCP rules ferentin_endpoint_mcp_rule can hold: call-time blocks.
  tool_rule = { for r in data.ferentin_endpoint_mcp_rules.all.rules :
    r.rule_id => contains(["tool_name", "command_binary", "tool_behavior"], r.match_kind) && r.action == "block"
  }

  # Whether to adopt each object, keyed by kind and import ID (a device group
  # and its posture override share an import ID).
  #
  # managed_by never changes, so an object created in the console and since
  # imported by another configuration still says "console". Its
  # last_modified_by = "iac" is the sign that some configuration writes it.
  wanted = { for o in concat(
    [for x in data.ferentin_device_groups.all.groups : { k = "g:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_endpoint_destination_rules.all.rules : { k = "d:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_endpoint_mcp_rules.all.rules : { k = "m:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_endpoint_policy_settings_scopes.all.scopes : { k = "p:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_endpoint_agent_approvals.all.approvals : { k = "a:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_mcp_local_servers.all.servers : { k = "l:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_mcp_policies.all.policies : { k = "c:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    [for x in data.ferentin_mcp_routes.all.routes : { k = "r:${x.import_id}", by = x.managed_by, last = x.last_modified_by }],
    ) : o.k => contains(local.adopt, o.by) && !(var.skip_last_written_by_terraform && o.last == "iac")
  }

  # MCP scope defaults live on the posture row and carry no provenance of their
  # own, so a scope's defaults are adopted with its posture row. A tenant with
  # no posture row yet still has defaults (built in); they are adopted when
  # console-created objects are.
  scope_wanted = { for s in data.ferentin_mcp_scope_defaults_scopes.all.scopes :
    s.import_id => lookup(local.wanted, "p:${s.import_id}", contains(local.adopt, "console"))
  }

  imports = concat(
    [for g in data.ferentin_device_groups.all.groups : {
      to = "ferentin_device_group.g_${local.label[g.group_id]}", id = g.import_id
    } if local.wanted["g:${g.import_id}"]],
    [for r in data.ferentin_endpoint_destination_rules.all.rules : {
      to = "ferentin_endpoint_destination_rule.d_${local.label[r.rule_id]}", id = r.import_id
    } if local.wanted["d:${r.import_id}"]],
    [for r in data.ferentin_endpoint_mcp_rules.all.rules : {
      to = "ferentin_endpoint_mcp_rule.m_${local.label[r.rule_id]}", id = r.import_id
    } if local.wanted["m:${r.import_id}"] && local.tool_rule[r.rule_id]],
    [for s in data.ferentin_endpoint_policy_settings_scopes.all.scopes : {
      # The tenant default is "default"; an override is named after its group.
      to = "ferentin_endpoint_policy_settings.${s.device_group_id == null ? "default" : "p_${lookup(local.label, s.device_group_id, s.device_group_id)}"}"
      id = s.import_id
    } if local.wanted["p:${s.import_id}"]],
    [for a in data.ferentin_endpoint_agent_approvals.all.approvals : {
      to = "ferentin_endpoint_agent_approval.a_${trim(replace(lower(a.catalog_slug), "/[^a-z0-9]+/", "_"), "_")}", id = a.import_id
    } if local.wanted["a:${a.import_id}"]],
    [for s in data.ferentin_mcp_local_servers.all.servers : {
      to = "ferentin_mcp_local_server.l_${local.label[s.server_id]}", id = s.import_id
    } if local.wanted["l:${s.import_id}"]],
    [for s in data.ferentin_mcp_scope_defaults_scopes.all.scopes : {
      to = "ferentin_mcp_scope_defaults.${s.device_group_id == null ? "default" : "s_${lookup(local.label, s.device_group_id, s.device_group_id)}"}"
      id = s.import_id
    } if local.scope_wanted[s.import_id]],
    [for p in data.ferentin_mcp_policies.all.policies : {
      to = "ferentin_mcp_policy.c_${local.label[p.policy_id]}", id = p.import_id
    } if local.wanted["c:${p.import_id}"]],
    [for r in data.ferentin_mcp_routes.all.routes : {
      to = "ferentin_mcp_route.r_${local.label[r.route_id]}", id = r.import_id
    } if local.wanted["r:${r.import_id}"]],
  )
}

output "import_blocks" {
  description = "One import block per object to adopt. Write it to a file with `terraform output -raw import_blocks`."
  value       = join("\n", [for i in local.imports : "import {\n  to = ${i.to}\n  id = \"${i.id}\"\n}\n"])
}

output "already_managed" {
  description = "Objects skipped: created by something not in adopt_managed_by, or last written by Terraform, so probably owned by another configuration."
  value = concat(
    [for g in data.ferentin_device_groups.all.groups : "device group ${g.name} (created by ${g.managed_by}, last written by ${g.last_modified_by})" if !local.wanted["g:${g.import_id}"]],
    [for r in data.ferentin_endpoint_destination_rules.all.rules : "destination rule ${r.name} (created by ${r.managed_by}, last written by ${r.last_modified_by})" if !local.wanted["d:${r.import_id}"]],
    [for r in data.ferentin_endpoint_mcp_rules.all.rules : "tool call rule ${r.name} (created by ${r.managed_by}, last written by ${r.last_modified_by})" if !local.wanted["m:${r.import_id}"] && local.tool_rule[r.rule_id]],
    [for s in data.ferentin_endpoint_policy_settings_scopes.all.scopes : "posture ${coalesce(s.device_group_id, "tenant default")} (created by ${s.managed_by}, last written by ${s.last_modified_by})" if !local.wanted["p:${s.import_id}"]],
    [for a in data.ferentin_endpoint_agent_approvals.all.approvals : "agent decision ${a.catalog_slug} (created by ${a.managed_by}, last written by ${a.last_modified_by})" if !local.wanted["a:${a.import_id}"]],
    [for s in data.ferentin_mcp_local_servers.all.servers : "local MCP server ${s.display_name} (created by ${s.managed_by}, last written by ${s.last_modified_by})" if !local.wanted["l:${s.import_id}"]],
    [for s in data.ferentin_mcp_scope_defaults_scopes.all.scopes : "MCP scope defaults ${coalesce(s.device_group_id, "tenant default")} (follows its posture row)" if !local.scope_wanted[s.import_id]],
    [for p in data.ferentin_mcp_policies.all.policies : "MCP policy ${p.name} (created by ${p.managed_by}, last written by ${p.last_modified_by})" if !local.wanted["c:${p.import_id}"]],
    [for r in data.ferentin_mcp_routes.all.routes : "MCP route ${r.name} (created by ${r.managed_by}, last written by ${r.last_modified_by})" if !local.wanted["r:${r.import_id}"]],
  )
}

output "mcp_server_rules" {
  description = "Endpoint MCP rules that allow, block or steer an MCP server. They get no import block: write each one as a ferentin_mcp_policy with targets (allow or block) or a ferentin_mcp_route (steer), then delete the rule."
  value = [for r in data.ferentin_endpoint_mcp_rules.all.rules :
    "${r.name}: ${r.action} on ${r.match_kind} [${join(", ", r.match_values)}] (${r.import_id})"
    if !local.tool_rule[r.rule_id]
  ]
}
