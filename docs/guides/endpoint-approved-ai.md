---
page_title: "Approve AI apps on managed endpoints"
subcategory: "Guides"
description: |-
  Allow the AI providers you sanction, pin one to its signed desktop app, and block the rest on every managed device, with a short ladder of destination rules and the tenant-default posture.
---

# Approve AI apps on managed endpoints

Allow the AI providers you sanction, pin one of them to its signed desktop app, and block the rest, on every managed device in the tenant. The whole policy is a handful of [`ferentin_endpoint_destination_rule`](../resources/endpoint_destination_rule.md) resources and the tenant-default [`ferentin_endpoint_policy_settings`](../resources/endpoint_policy_settings.md) row.

The configuration is the [`endpoint-approved-ai`](https://github.com/ferentin-net/terraform-provider-ferentin/tree/main/examples/endpoint-approved-ai) example. It uses no device groups and no MCP policies, so it is the place to start. The [`endpoint-fleet`](https://github.com/ferentin-net/terraform-provider-ferentin/tree/main/examples/endpoint-fleet) example builds on it with device groups, an MCP policy, a tool call rule, posture overrides and a staged rollout.

## What you build

Destination rules are evaluated **on the device**, in ascending `priority`, and the **first match wins**:

| Priority | Action | Rule | Matches |
| --- | --- | --- | --- |
| 10 | `allow` | Approved AI: Anthropic | `.anthropic.com`, `.claude.ai`, from any app |
| 20 | `allow` | Approved AI: ChatGPT desktop | `api.openai.com`, `.chatgpt.com`, only from the ChatGPT desktop app |
| 30 | `block` | Block OpenAI outside approved apps | the same OpenAI hosts, from every other app |
| 40 | `block` | Block unapproved AI | `.deepseek.com` |
| 50 | `block` | Block LLM router: openrouter | the hosts the AI catalog lists for OpenRouter, from any app |
| — | `default_destination_action` | When no rule matches | `allow`, until you choose `block` |

## Before you start

- Devices enrolled and running the Ferentin endpoint agent, with its content filter enabled. Destination rules are enforced by the filter; a device without it does not enforce them.
- A provider configured for the tenant, with the `policy:rw` scope. See the [provider overview](../index.md) for authentication.

## 1. Allow the sanctioned providers

```terraform
resource "ferentin_endpoint_destination_rule" "approved_anthropic" {
  name              = "Approved AI: Anthropic"
  priority          = 10
  action            = "allow"
  destination_kind  = "host"
  destination_hosts = [".anthropic.com", ".claude.ai"]
}
```

Destination rules `allow` or `block`. `steer` is not available on them yet: only MCP traffic is steered today, through the tenant's public edge.

A bare host (`api.openai.com`) matches that host alone. A leading dot (`.anthropic.com`) matches the domain and every host under it.

-> Write subdomain patterns as `.example.com`, not `*.example.com`. The two mean the same thing, but endpoint agents without ferentin-endpoint#1246 refuse the `*.` form, and one host an agent refuses makes it refuse the tenant's **whole** endpoint policy and keep its last-known-good one.

`destination_kind = "host"` matches exactly the hosts you list. To match a provider from the platform's AI catalog instead, so that a new provider host is covered without editing the rule, use `destination_kind = "ai_provider"` with a `catalog_slug`.

~> `catalog_slug` names an app, an agent or a router in the endpoint AI catalog, such as `claude-ai`, `chatgpt` or `openrouter`. It is not the vendor slug `ferentin_llm_provider` uses: a rule with `catalog_slug = "openai"` or `"anthropic"` is accepted and matches nothing.

## 2. Pin OpenAI to the ChatGPT desktop app

Two rules on the same hosts: a narrow `allow` above a broad `block`.

```terraform
locals {
  openai_hosts = ["api.openai.com", ".chatgpt.com"]
}

resource "ferentin_endpoint_destination_rule" "approved_chatgpt_desktop" {
  name              = "Approved AI: ChatGPT desktop"
  priority          = 20
  action            = "allow"
  destination_kind  = "host"
  destination_hosts = local.openai_hosts
  app_team_ids      = ["2DC432GLL2"] # codesign -dv /Applications/ChatGPT.app
}

resource "ferentin_endpoint_destination_rule" "block_openai_elsewhere" {
  name              = "Block OpenAI outside approved apps"
  priority          = 30
  action            = "block"
  destination_kind  = "host"
  destination_hosts = local.openai_hosts
}
```

Traffic from the ChatGPT app matches rule 20 and is allowed. The same hosts reached from a browser, `curl` or any other app skip rule 20, because the app filter does not match, and land on rule 30.

`app_team_ids` matches the Apple Developer Team ID that signed the app, so a renamed or re-bundled copy signed by someone else does not match. Read it from the app itself:

```sh
codesign -dv /Applications/ChatGPT.app 2>&1 | grep TeamIdentifier
```

`app_bundle_ids` and `app_signing_ids` narrow by bundle and signing identifier the same way.

A pin proves which signed program is running, not what code it runs. Prefer a Team ID plus `app_signing_ids` to a Team ID alone, so the vendor's other apps do not inherit the `allow`, and take care allowing an app that runs third-party code: an editor, or an Electron app with its RunAsNode fuse on such as Visual Studio Code or Cursor, passes the pin for anything it is made to run. The admin console warns about such a pin on an `allow` rule; `terraform plan` does not.

~> An empty app filter means **any app**. Leaving `app_team_ids` empty on rule 20 allows OpenAI from everything and makes rule 30 unreachable. The example's variable refuses an empty list for this reason.

## 3. Block the rest

```terraform
resource "ferentin_endpoint_destination_rule" "block_unapproved" {
  name              = "Block unapproved AI"
  priority          = 40
  action            = "block"
  destination_kind  = "host"
  destination_hosts = [".deepseek.com"]
}
```

Add hosts here as you find unsanctioned services. Keep blocks below the allows they would otherwise shadow: the first match ends evaluation.

### Block LLM routers

A router such as OpenRouter resells many vendors' models behind one key. A tool pointed at one passes every rule that names a vendor's hosts, so block the routers you do not sanction:

```terraform
resource "ferentin_endpoint_destination_rule" "block_llm_routers" {
  for_each = toset(["openrouter"])

  name             = "Block LLM router: ${each.key}"
  priority         = 50
  action           = "block"
  destination_kind = "ai_provider"
  catalog_slug     = each.key
  catalog_roles    = ["model_api"]
}
```

The catalog has an entry for each of these hosted routers: `openrouter`, `requesty`, `vercel-ai-gateway`, `cloudflare-ai-gateway`, `portkey`, `helicone`, `kilo-gateway`, `opencode-zen`, `poe-api`, `nanogpt`, `huggingface-inference-providers`, `llmgateway-io`, `aimlapi`, `eden-ai`, `zenmux`, `fastrouter`, `abacus-routellm`, `orcarouter`, `302-ai` and `aihubmix`. With `catalog_roles` set, the platform refuses a slug it does not know, so a misspelled router fails the apply.

A block covers everything on the router's hosts. For OpenRouter, Kilo Gateway, OpenCode Zen, NanoGPT, ZenMux, Abacus.AI RouteLLM, OrcaRouter and AIHubMix that includes a website or an app of their own. `cloudflare-ai-gateway` does not cover the gateway's REST path on `api.cloudflare.com`, which every Cloudflare product shares. Self-hosted gateways such as LiteLLM have no fixed host: list yours in the rule above.

## 4. Set the fallthrough

```terraform
resource "ferentin_endpoint_policy_settings" "default" {
  default_destination_action = "allow"
}
```

With `allow`, the rules act as a deny list with pinned exceptions. With `block`, they become an **allowlist**: anything they do not allow is blocked on the device, including traffic you did not expect. Try `block` on one machine before the fleet.

~> This resource is an **upsert**. On a tenant whose posture was configured in the console, `apply` adopts the existing row and writes the attributes in your config, along with the provider's defaults for attributes it leaves out: `false` for `ech_strip_enabled`, `doh_block_enabled` and `quic_block_enabled`, and an empty `mcp_gateway_url`. Read the first `plan` and copy any values you want to keep into the config. Attributes with no default, such as `hook_rule_enforcement`, keep what the tenant has.

## 5. Apply, then activate

```sh
terraform init
terraform plan
terraform apply
```

!> `terraform apply` **stages** the change; it does not ship it. Devices pick up new rules and posture only after an operator activates the pending changes in the admin console. Until then the console shows the policy as changed, and the fleet keeps enforcing the previous one. An activation ships every staged change in the tenant, not only this one.

## 6. Verify on a device

From a managed Mac, after activation:

```sh
curl -sS -o /dev/null -w '%{http_code}\n' https://api.anthropic.com   # answers: rule 10
curl -sS -o /dev/null -w '%{http_code}\n' https://api.openai.com      # refused: rule 30, curl is not ChatGPT
```

The ChatGPT desktop app keeps working, through rule 20. Each rule's row in the console's endpoint policy page counts the devices it reached.

## Tightening

Two posture settings close the gaps this rule set leaves. Each is a variable in the example:

| Variable | Effect |
| --- | --- |
| `default_destination_action = "block"` | Unmatched AI destinations are blocked. The rules become the allowlist. |
| `unnamed_flow_block_enabled = true` | Port-443 flows to bare public IPs, which no host rule can match, are dropped. List VPN concentrators and other infrastructure reached by IP in `unnamed_flow_exempt_cidrs` first. |

Change one at a time, and activate after each apply.

## Removing it

`terraform destroy` deletes the rules. It does **not** reset the tenant-default posture: the platform refuses to delete the row every device resolves through, so Terraform drops it from state and the fleet keeps the last applied posture. To leave the fleet permissive, apply `default_destination_action = "allow"` and `unnamed_flow_block_enabled = false` first, activate, then destroy.

## Next

- [Govern MCP servers on managed endpoints](../guides/endpoint-mcp-servers.md): steer sanctioned remote MCP servers through the gateway, and block the rest.
- [Block risky tool calls from coding agents](../guides/endpoint-tool-calls.md): count, then deny, the commands and tools agents should never run.
- [Keep PII and card data out of coding agents](../guides/endpoint-data-protection.md): log, then block, SSNs and card numbers in what coding agents are given, run and read.
- [Bring an existing endpoint policy under Terraform](../guides/endpoint-adopt-existing.md): import what was configured in the console, with a first apply that changes nothing.

## The complete configuration

```terraform
# Approved AI on managed endpoints: allow the sanctioned providers, pin one of
# them to its signed desktop app, and block the rest.
#
# Destination rules are evaluated ON-DEVICE, first match wins by ascending
# priority:
#
#   10  allow  Anthropic, from any app
#   20  allow  OpenAI, only from the ChatGPT desktop app (by Apple Team ID)
#   30  block  OpenAI from everything else (browsers, scripts, other apps)
#   40  block  DeepSeek
#   50  block  LLM routers (OpenRouter), one rule for each
#
# Everything no rule matches falls through to the tenant-default posture's
# `default_destination_action` (allow, unless you set it to block).
#
# One tenant, no device groups and no MCP rules: this is the starting point.
# ../endpoint-fleet/ adds groups, MCP rules, posture overrides and a staged
# rollout.
#
# `terraform apply` STAGES the change. Devices pick it up only after someone
# activates the pending changes in the admin console.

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
  # Needs `policy:rw` for the rules and the posture.
  profile = var.profile
}

locals {
  # One host list for the allow and the block that follows it, so the two
  # rules cannot drift apart. A bare host matches only itself; a leading dot
  # matches the domain and every host under it. Prefer ".example.com" to
  # "*.example.com": agents without ferentin-endpoint#1246 refuse the `*.`
  # form, and one refused host makes an agent refuse the whole policy.
  openai_hosts = ["api.openai.com", ".chatgpt.com"]
}

resource "ferentin_endpoint_destination_rule" "approved_anthropic" {
  name              = "Approved AI: Anthropic"
  priority          = 10
  action            = "allow"
  destination_kind  = "host"
  destination_hosts = [".anthropic.com", ".claude.ai"]
}

# The allow is narrowed to one signed app; the block below catches every other
# app reaching the same hosts. Swap the order and the block wins for everyone.
resource "ferentin_endpoint_destination_rule" "approved_chatgpt_desktop" {
  name              = "Approved AI: ChatGPT desktop"
  priority          = 20
  action            = "allow"
  destination_kind  = "host"
  destination_hosts = local.openai_hosts
  app_team_ids      = var.chatgpt_team_ids
}

resource "ferentin_endpoint_destination_rule" "block_openai_elsewhere" {
  name              = "Block OpenAI outside approved apps"
  priority          = 30
  action            = "block"
  destination_kind  = "host"
  destination_hosts = local.openai_hosts
}

resource "ferentin_endpoint_destination_rule" "block_unapproved" {
  name              = "Block unapproved AI"
  priority          = 40
  action            = "block"
  destination_kind  = "host"
  destination_hosts = var.blocked_hosts
}

# A router resells many vendors' models behind one key, so a tool pointed at one
# passes the rules above. Each router has its own entry in the endpoint AI
# catalog, which knows its hosts. catalog_roles makes the platform refuse a slug
# it does not know; without it, a misspelled slug would match nothing.
resource "ferentin_endpoint_destination_rule" "block_llm_routers" {
  for_each = var.blocked_llm_routers

  name             = "Block LLM router: ${each.key}"
  priority         = 50
  action           = "block"
  destination_kind = "ai_provider"
  catalog_slug     = each.key
  catalog_roles    = ["model_api"]
}

# The tenant-default posture row, which every device (grouped or not) resolves
# through. This is an upsert: on a tenant that already has posture, apply
# ADOPTS the row instead of failing. Read the first plan before approving it,
# because the attributes below are written on every apply.
resource "ferentin_endpoint_policy_settings" "default" {
  default_destination_action = var.default_destination_action

  # Port-443 flows to bare public IPs have no hostname for a rule to match.
  # Off by default: on a working Mac it also catches VPNs and other
  # infrastructure reached by IP, so list those in the exemptions first.
  unnamed_flow_block_enabled = var.unnamed_flow_block_enabled
  unnamed_flow_exempt_cidrs  = var.unnamed_flow_exempt_cidrs

  # Leaving this null CLEARS a gateway URL the tenant already has, and the
  # agent stops rewriting MCP client configs. Set it to keep one.
  mcp_gateway_url = var.mcp_gateway_url
}

output "rule_ladder" {
  description = "Destination rules in evaluation order. First match wins, so read top down."
  value = sort([
    for r in concat([
      ferentin_endpoint_destination_rule.approved_anthropic,
      ferentin_endpoint_destination_rule.approved_chatgpt_desktop,
      ferentin_endpoint_destination_rule.block_openai_elsewhere,
      ferentin_endpoint_destination_rule.block_unapproved,
    ], values(ferentin_endpoint_destination_rule.block_llm_routers)) : format("%04d %-5s %s", r.priority, r.action, r.name)
  ])
}

output "posture_provenance" {
  description = <<-EOT
    Provenance of the tenant-default posture row. `managed_by = "console"`
    means Terraform adopted a row first configured in the admin console;
    `last_modified_by = "console"` on a Terraform-managed row means someone
    edited it by hand since the last apply.
  EOT
  value = {
    managed_by       = ferentin_endpoint_policy_settings.default.managed_by
    last_modified_by = ferentin_endpoint_policy_settings.default.last_modified_by
    version          = ferentin_endpoint_policy_settings.default.version
  }
}
```

The variables, with their validation, are in the example's [`variables.tf`](https://github.com/ferentin-net/terraform-provider-ferentin/blob/main/examples/endpoint-approved-ai/variables.tf).
