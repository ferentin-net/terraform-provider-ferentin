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
