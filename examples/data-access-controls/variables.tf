variable "profile" {
  type        = string
  description = "Shared-config profile holding the tokens `ferentin login --profile <name>` stashed in the OS keyring."
  default     = "prod"
}

variable "mode" {
  type        = string
  description = "enforce, or report_only to record what the rules would refuse or drop on the audit trail and change nothing. Start with report_only."
  default     = "report_only"

  validation {
    condition     = contains(["enforce", "report_only"], var.mode)
    error_message = "mode is enforce or report_only."
  }
}

variable "team_group" {
  type        = string
  description = "The identity provider group the rules apply to."
  default     = "Account Managers"
}

# Server UUIDs: ferentin_mcp_server.<name>.server_id, or the server's page in
# the admin console. Each must be a server of the platform's catalog connector,
# reached through the cloud gateway.
variable "drive_server_id" {
  type        = string
  description = "UUID of the tenant's Google Drive MCP server."
}

variable "slack_server_id" {
  type        = string
  description = "UUID of the tenant's Slack MCP server."
}

variable "salesforce_server_id" {
  type        = string
  description = "UUID of the tenant's Salesforce MCP server."
}

variable "notion_server_id" {
  type        = string
  description = "UUID of the tenant's Notion MCP server."
}

variable "notion_customer_page_ids" {
  type        = list(string)
  description = "Notion page or database ids the team works in: 32 hex digits, with or without dashes, from the page's URL."
}
