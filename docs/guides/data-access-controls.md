---
page_title: "Data Access Controls: confine AI agents to the folders, channels, records and pages they need"
subcategory: "Guides"
description: |-
  Narrow Google Drive, Slack, Salesforce, Notion, OneDrive and Box MCP servers to the folders, channels, records and pages a policy names, enforced on every tool call and on every search result.
---

# Data Access Controls

A connector's own OAuth scopes are coarse. A Drive connection reaches every file the person can see, and a Slack connection every channel they are in. An MCP policy that allows `search_files` allows searching all of it.

Data Access Controls narrow that. The `resource_scopes` attribute of [`ferentin_mcp_policy`](../resources/mcp_policy.md) confines a connector server to the folders, channels, records or pages its rules name. Ferentin's cloud gateway enforces the rules on every tool call, and it filters every search, list and history result before the agent sees it: a search never returns a file, message, record or page outside the rules, and no snippet from one.

The configuration is the [`data-access-controls`](https://github.com/ferentin-net/terraform-provider-ferentin/tree/main/examples/data-access-controls) example.

## Before you start

- The tenant has the **Data Access Controls** add-on, the tenant feature `data_access_controls`. Ferentin turns it on per tenant. Without it the platform refuses a policy that adds or changes rules (`data_access_controls_not_enabled`), and the `resource-scope-connectors` listing answers 403. Rules already stored stay enforced, and removing them still works.
- A provider configured for the tenant with `mcp:policies:rw` (or `policy:rw`). See the [provider overview](../index.md).
- The servers are the tenant's servers of Ferentin's catalog connectors: **Google Drive**, **Slack**, **Salesforce**, **Notion**, **OneDrive** and **Box**. A server you added from your own URL is not one, even with the same name.
- The servers are reached through the cloud gateway. A server routed through an edge site, and a local server, cannot be narrowed: the platform refuses the policy.

## How the rules work

A rule names a `connector`, a resource `type`, the `actions` it allows (`read`, `search`, `write`) and its roots in `match`. Each value is one root, and a root reaches itself and everything under it.

```hcl
resource_scopes = [{
  connector = "google-drive"
  type      = "folder"
  actions   = ["read", "search"]
  match     = { paths = ["My Drive/Customers/customer_*/**"] }
  except    = [{ paths = ["**/*_legal/**"] }]
}]
```

- **Patterns are globs**: `*` matches one path segment or part of a name, `**` any depth. Names are matched without regard to case.
- **Every tool is one action.** Searches and lists are `search`, reading one item is `read`, and creating, changing, moving or deleting is `write`.
- **A tool the connector's rules cannot check is refused** on a narrowed server. A tool the vendor adds later is refused until Ferentin supports it.
- **Anything the gateway cannot check is refused**, never passed: a resource it cannot identify, a lookup that fails or times out, an answer in a shape it does not expect.
- **Only tool calls are checked.** On a narrowed server, resources, prompts and completions are refused or listed empty. An MCP App's view is still served.

Lookups are made with the person's own connection to the vendor, never a shared credential, so a rule can never reach more than the person can.

### When several policies match

- **A scope only narrows what a server reaches.** A matching policy that grants the server without rules adds no reach, so a broad "everyone may use Drive" policy does not cancel a narrow one.
- **An allow with rules still grants.** It grants its servers to everyone its `criteria` match, narrowed. Without `criteria` that is everyone in the tenant, so give it `criteria`.
- **Allows add up.** The reach is every root of every matching allow's rules.
- **Excepts and denies take away.** Every `except` of every matching allow applies, and so does every matching deny's rules, whatever an allow grants.

A `deny` with rules refuses the resources its rules name, for everyone it matches. It names no tools, no `except` and no `remove_fields`. Give it `criteria` as well: a deny with rules and no criteria narrows the server for the whole tenant, so everyone's calls there are checked, and tools, resources and prompts the checks do not cover are refused for everyone.

### When rules take effect

The gateway reads a caller's rules from the policies matched when their MCP token was issued.

- A new policy with rules, or a switch from `report_only` to `enforce`, applies from each caller's **next token**. Until then their calls run as before.
- Removing or widening rules applies at once.

So after an apply that adds or tightens rules, expect the change to reach each person as their token is renewed, not at the moment the apply finishes.

### Restrictions on the policy

- Only an `allow` or a `deny` carries rules.
- The policy names `provider_instances` and no `targets`, and every server has a rule for its connector.
- `criteria` uses identity conditions only (`groups`, `department`, `client_id` and the like). The gateway reads a caller's rules from the policies matched when their token was issued, so a time-of-day or request condition would never be checked.

The provider checks what it can at plan time. The platform checks the rest when you apply, and refuses a policy it cannot enforce rather than storing it.

## Google Drive

```hcl
resource_scopes = [{
  connector = "google-drive"
  type      = "folder"
  actions   = ["read", "search"]
  match     = { paths = ["My Drive/Customers/customer_*/**"] }
  except    = [{ paths = ["**/*_legal/**"] }]
}]
```

| Key | Holds |
|---|---|
| `paths` | Folder path globs, starting at the drive's name: `My Drive/...` |
| `folder_ids` | Folder ids, from a folder's URL |

- A search is narrowed to the folders your paths resolve to, and every result is still checked.
- `My Drive/Customers/*/**` reaches every file under every customer folder. `**/customer_*/**` reaches customer folders anywhere; the gateway cannot narrow such a search in advance, so it searches and then filters.
- Covered tools: searching, reading, downloading, permissions and revisions, and writes (create, update, copy, trash, comment replies). Recent files and anything else not covered are refused on a narrowed server.
- **Shared drives**: rules by path on a shared drive are refused for now. Use `folder_ids` for folders on a shared drive.

## Slack

```hcl
resource_scopes = [{
  connector = "slack"
  type      = "channel"
  actions   = ["read", "search", "write"]
  match = {
    names         = ["customer_*"]
    channel_types = ["public_channel"]
  }
}]
```

| Key | Holds |
|---|---|
| `names` | Channel name globs, without the `#` |
| `channel_ids` | Channel ids (`C...` or `G...`) |
| `channel_types` | Narrows every root to `public_channel`, `private_channel` or both |

- A search returns only messages in the channels the rule reaches. With `channel_ids` rules (up to 10) the search is sent once per channel; with `names` rules it is sent as asked and filtered, reading up to three more pages to refill what filtering removed.
- Reading a channel by id outside the rule is refused without Slack being asked for its history.
- A channel the person is not a member of cannot be matched by name, so a rule by `names` or `channel_types` refuses it. Use `channel_ids` to grant one.
- A direct message or group message is not a channel, and is refused on a narrowed server.

## Salesforce

```hcl
resource_scopes = [{
  connector = "salesforce"
  type      = "record"
  actions   = ["read", "search", "write"]
  match = {
    objects = ["Account", "Contact", "Case"]
    where = [{
      field = "Account.Type"
      op    = "equals"
      value = jsonencode("Customer")
    }]
  }
  remove_fields = ["Account.AnnualRevenue"]
}]
```

| Key | Holds |
|---|---|
| `objects` | Object API names |
| `where` | Conditions every kept record meets, ANDed. `equals` and `not_equals` take `value`; `in` and `not_in` take `values`. Both are JSON-encoded: `jsonencode("Customer")`, `jsonencode(["Customer", "Partner"])` |
| `remove_fields` | Fields stripped from every record kept |

- A query on an object the rule does not name is refused before it runs.
- Records are kept only when a check made with the person's own connection returns them under `where`.
- Refused: aggregate queries such as `COUNT()` (the count would reveal records outside the rule), sub-queries and relationship filters, and a filter on a removed field.
- A create must meet `where` from its own values, and an update may not change a field `where` reads.
- A formula field computed from a removed field must be listed in `remove_fields` too.
- Salesforce rules take no `except`.

## Notion

```hcl
resource_scopes = [{
  connector = "notion"
  type      = "page"
  actions   = ["read", "search"]
  match     = { page_ids = ["1f2e3d4c5b6a49788796a5b4c3d2e1f0"] }
}]
```

| Key | Holds |
|---|---|
| `page_ids` | Page or database ids: 32 hex digits, with or without dashes, from the page's URL |

- A search returns only the pages the rule reaches. With up to 10 `page_ids` it is sent once per page; with more it is sent as asked and filtered.
- **A grant reaches a page and the database rows below it, not its plain sub-pages.** Notion does not report which page a plain sub-page sits under, so the gateway cannot place it. Grant each plain page you need by its id.
- **Do not use `except` on Notion.** For the same reason, an except or a deny by page id refuses every Notion page on the server.
- Writes that mention or tag another page are allowed only when that page is in reach too.

## OneDrive

`connector = "onedrive"`, `type = "folder"`, with `paths` (starting inside the drive: `Documents/...`) and `item_ids`. Sharing links are refused on a narrowed server: a link would carry a file out of every rule.

## Box

```hcl
resource_scopes = [{
  connector = "box"
  type      = "folder"
  actions   = ["read", "search"]
  match     = { paths = ["Customers/customer_*/**"] }
  except    = [{ paths = ["**/Legal/**"] }]
}]
```

| Key | Holds |
|---|---|
| `paths` | Folder path globs, starting inside All Files: `Customers/...`, never `All Files/...` |
| `folder_ids` | Folder ids: the digits at the end of a folder's URL. `0` is All Files |

- A search is sent once per folder the rule reaches, with path rules resolved to folders first, and every result is still checked. Searching the trash is refused.
- Box numbers files and folders separately, so a file can share a folder's id. A file is reached only through the folders above it, never by its own id in `folder_ids`.
- Writes (uploading a file, creating a Box Note or a folder, commenting, copying) need their target folder in reach. Copying a folder with an `except` under it is refused.
- Refused on a narrowed server: metadata search and folder-name search, web links, collaborations, metadata-template writes, and the tools Box serves only once an admin turns them on (moves, property and metadata updates, uploading a new version).
- The gateway needs only read access to check the rules.

## Roll out with report_only

A `report_only` policy runs every call as today and records on the audit trail what its rules would have refused or dropped (`metadata.resource_scope` on each MCP event). It also grants nothing, so do not make a report-only allow the team's only grant to a server. The example keeps the team's access in an enforcing policy without rules, `team_servers`, and starts the narrow policies as `report_only`:

```sh
terraform apply -var mode=report_only
# read the MCP events for the team's calls, then:
terraform apply -var mode=enforce
```

`team_servers` can stay once the rules enforce: a grant without rules adds no reach to a narrowed server.

Report-only compares the answer a call got with what the rules would have kept. When the rules would have changed the call itself (a Slack or Notion search narrowed per channel or page, a forced argument), the two cannot be compared, and the event records `not_comparable`. For those searches report-only tells you little: check them with a small group on `enforce` instead.

Switching to `enforce` reaches each person at their next token (see [When rules take effect](#when-rules-take-effect)).

## What a refused call looks like

The agent gets a JSON-RPC error with code `-32002` and `data.type` `out_of_scope`: "The request reaches a resource your organization's data access controls do not allow." It never names the resource. The MCP event in the audit trail does, under `metadata.resource_scope`.

## Check a rule before you apply it

- **What would happen?** `POST /admin/tenants/{tenantId}/mcp-policies/explain` with a server, a person's claims, a tool and its `arguments` answers what the rules would do to that call. It makes no call to the vendor, so a check that needs to look a resource up with the person's connection is answered `depends_on_lookup`.
- **What a rule can say:** `GET /admin/tenants/{tenantId}/mcp-policies/resource-scope-connectors` lists each connector's keys, the tools it covers and the tenant's servers a rule can narrow.

## Changes made in the console

The platform stores rules in canonical form (ids case-folded, Notion page ids dashed). Terraform keeps your spelling in `resource_scopes` and shows the platform's in `stored_resource_scopes`, so canonical spelling does not show as drift. A rule changed in the admin console does: the next plan shows it in `resource_scopes`, and an apply puts back what the configuration says. Removing `resource_scopes` from a policy clears its rules.

## The full example

```terraform
# Data Access Controls: confine a team's AI agents to the customer folders,
# channels, records and pages they work on, inside Google Drive, Slack,
# Salesforce and Notion.
#
# Each policy grants the team a connector server and narrows it with
# `resource_scopes`. The cloud gateway enforces the rules on every tool call
# and filters every search, list and history result, so a search never returns
# anything outside them. A scope only narrows: a broader policy without one
# does not widen it.
#
# When rules take effect: the gateway reads a caller's rules from the policies
# matched when their MCP token was issued. A new policy with rules, or a switch
# from report_only to enforce, applies from each caller's next token. Removing
# or widening rules applies at once.
#
# Rolling out: the team keeps its access through `team_servers`, an enforcing
# grant with no rules, and the scoped policies start as report_only. Every call
# then runs as today while the audit trail records what the rules would have
# refused or dropped (metadata.resource_scope on each MCP event). Switch them to
# "enforce" once that reads right. `team_servers` can stay: a grant without
# rules adds no reach to a scoped server, so it never widens the rules.
#
# Do not start with the scoped allows as the team's only grant: a report_only
# policy decides nothing, so it grants nothing either.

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
  # Needs mcp:policies:rw (or policy:rw).
  profile = var.profile
}

locals {
  # A policy with resource_scopes may use identity conditions only: the gateway
  # reads a caller's rules from the policies matched when their token was
  # issued, so a time-of-day condition would never be checked.
  team = [{
    operator = "AND"
    type     = "claims"
    conditions = [{
      field    = "groups"
      operator = "contains"
      value    = jsonencode(var.team_group)
    }]
  }]
}

# The team's access to the four servers, enforcing, with no rules.
resource "ferentin_mcp_policy" "team_servers" {
  name     = "data-access-team-servers"
  priority = 50
  provider_instances = [
    var.drive_server_id, var.slack_server_id, var.salesforce_server_id, var.notion_server_id,
  ]
  criteria = local.team

  effect = { type = "allow" }
}

# Google Drive: the customer folders, read and searched, but not their legal
# sub-folders. Paths start at the drive's name ("My Drive/..."). A search is
# narrowed to the folders the paths resolve to, and every result is still
# checked against the rules. Tools the rules cannot check (recent files, for
# one) are refused on this server.
resource "ferentin_mcp_policy" "drive" {
  name               = "data-access-drive-customers"
  priority           = 40
  mode               = var.mode
  provider_instances = [var.drive_server_id]
  criteria           = local.team

  effect = {
    type    = "allow"
    message = "Drive access is limited to the Customers folders."
  }

  resource_scopes = [{
    connector = "google-drive"
    type      = "folder"
    actions   = ["read", "search"]
    match     = { paths = ["My Drive/Customers/customer_*/**"] }
    except    = [{ paths = ["**/*_legal/**"] }]
  }]
}

# Slack: public channels named customer_*, read, searched and posted to. A
# search returns only messages in those channels: with name rules it is sent
# once and filtered, and with channel_ids rules it is sent once per channel. A
# channel the person is not a member of cannot be matched by name, so it is
# refused, and so is a direct message.
resource "ferentin_mcp_policy" "slack" {
  name               = "data-access-slack-customers"
  priority           = 40
  mode               = var.mode
  provider_instances = [var.slack_server_id]
  criteria           = local.team

  effect = { type = "allow" }

  resource_scopes = [{
    connector = "slack"
    type      = "channel"
    actions   = ["read", "search", "write"]
    match = {
      names         = ["customer_*"]
      channel_types = ["public_channel"]
    }
  }]
}

# Salesforce: customer accounts and their contacts and cases, without annual
# revenue or tax id. Records are kept only when a check made with the person's
# own connection returns them under the rule. A query the gateway cannot check
# (an aggregate such as COUNT(), a sub-query, a filter on a removed field) is
# refused, and so is an object the rule does not name.
resource "ferentin_mcp_policy" "salesforce" {
  name               = "data-access-salesforce-customers"
  priority           = 40
  mode               = var.mode
  provider_instances = [var.salesforce_server_id]
  criteria           = local.team

  effect = { type = "allow" }

  resource_scopes = [{
    connector = "salesforce"
    type      = "record"
    actions   = ["read", "search", "write"]
    match = {
      objects = ["Account", "Contact", "Case"]
      where = [{
        field  = "Account.Type"
        op     = "in"
        values = jsonencode(["Customer", "Customer - Direct"])
      }]
    }
    # A formula field computed from one of these must be listed too.
    remove_fields = ["Account.AnnualRevenue", "Account.Tax_ID__c"]
  }]
}

# Notion: the customer pages and databases the team works in, by page id. A
# grant reaches the page and the database rows below it. Notion does not say
# which page a plain sub-page sits under, so grant each plain page you need,
# and do not use except on Notion: an except by page id refuses every page.
resource "ferentin_mcp_policy" "notion" {
  name               = "data-access-notion-customers"
  priority           = 40
  mode               = var.mode
  provider_instances = [var.notion_server_id]
  criteria           = local.team

  effect = { type = "allow" }

  resource_scopes = [{
    connector = "notion"
    type      = "page"
    actions   = ["read", "search"]
    match     = { page_ids = var.notion_customer_page_ids }
  }]
}

# A deny's rules refuse resources for everyone it matches, whatever an allow
# grants: here, Drive folders named *_hr anywhere, for the team. A deny with
# rules names no tools, no except and no remove_fields.
#
# Give a deny with rules criteria too. Without them it narrows Drive for the
# whole tenant: everyone's calls on the server are checked, tools the checks do
# not cover are refused, and so are resources, prompts and completions.
resource "ferentin_mcp_policy" "drive_no_hr" {
  name               = "data-access-drive-no-hr"
  priority           = 10
  mode               = var.mode
  provider_instances = [var.drive_server_id]
  criteria           = local.team

  effect = {
    type    = "deny"
    message = "HR folders are not available to AI agents."
  }

  resource_scopes = [{
    connector = "google-drive"
    type      = "folder"
    actions   = ["read", "search", "write"]
    match     = { paths = ["**/*_hr/**"] }
  }]
}
```
