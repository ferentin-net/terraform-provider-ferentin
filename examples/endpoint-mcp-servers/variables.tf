variable "profile" {
  type        = string
  description = "Shared-config profile holding the tokens `ferentin login --profile <name>` stashed in the OS keyring."
  default     = "prod"
}

variable "mcp_gateway_url" {
  type        = string
  description = "The tenant's MCP gateway on the public edge: https://<tenant-short-name>.mcp.ferentin.net/v1, with no trailing slash. Approved MCP client configs are rewritten to it, and the routes append /mcp/<server-slug>."
  default     = "https://acme.mcp.ferentin.net/v1"

  validation {
    condition     = startswith(var.mcp_gateway_url, "https://") && !endswith(var.mcp_gateway_url, "/")
    error_message = "mcp_gateway_url must be https:// (http:// downgrades every governed MCP session to cleartext) and have no trailing slash."
  }
}

variable "steered_remote_servers" {
  type = map(object({
    # Hostnames developers' MCP clients connect to for this server.
    hosts = list(string)
    # The slug of the enabled MCP server in this tenant the hosts are steered
    # to (ferentin_mcp_server.<name>.slug, or the registry in the console).
    server_slug = string
  }))
  description = "Sanctioned remote MCP servers, keyed by a short name."

  default = {
    github = {
      hosts       = ["api.githubcopilot.com"]
      server_slug = "github"
    }
  }
}

variable "blocked_remote_hosts" {
  type        = list(string)
  description = "Remote MCP server hostnames blocked on every device. Bare hostnames: no scheme, port or path."
  default     = ["mcp.unvetted.example"]
}

variable "blocked_local_packages" {
  type        = list(string)
  description = "Local (stdio) MCP server packages blocked on every device, as exact registry-qualified ids: npm:@scope/name, pypi:name or oci:…. No wildcards."
  default     = ["npm:@example/unvetted-mcp"]
}

variable "server_approval" {
  type        = string
  description = <<-EOT
    What the agent does with an MCP server config that no policy decides and
    that is not approved in the registry:

      report_only — report it, change nothing on the machine (default here)
      quarantine  — move the entry aside so the client cannot load it; the
                    developer can appeal
      block       — the server does not start
  EOT
  default     = "report_only"

  validation {
    condition     = contains(["report_only", "quarantine", "block"], var.server_approval)
    error_message = "server_approval must be report_only, quarantine or block."
  }
}

variable "tool_vetting_risk_policy" {
  type = object({
    low    = string
    medium = string
    high   = string
  })
  description = "What developers get from an unvetted local MCP tool at each risk rating: allow, ask_once, ask_every_call or deny. An ask_* tier needs approval routing configured first."
  default = {
    low    = "allow"
    medium = "deny"
    high   = "deny"
  }
}

variable "default_destination_action" {
  type        = string
  description = "What happens to AI traffic no destination rule matches: allow or block. Declared because this config owns the tenant-default posture row, and the provider writes its default (allow) when it is left out."
  default     = "allow"

  validation {
    condition     = contains(["allow", "block"], var.default_destination_action)
    error_message = "default_destination_action must be allow or block."
  }
}

variable "approved_local_servers" {
  type = map(object({
    display_name = string
    # The command line the approval covers, as the client's config spells it.
    # `*` matches exactly one argument. Shipped verbatim to every device: put
    # `*` where anything private would go.
    argv_template = list(string)
    # Hosts it may connect to. Start with mode "report", then "enforce".
    network = optional(object({
      mode  = optional(string, "report")
      hosts = list(string)
    }))
    # Files it may use, as absolute or ~/ paths. Leave it out for a server that
    # sandboxes its own child processes: it cannot run inside another sandbox.
    containment = optional(object({
      mode  = optional(string, "report")
      read  = optional(list(string))
      write = optional(list(string))
    }))
  }))
  description = "Local (stdio) MCP servers approved tenant-wide, keyed by a short name, with optional limits on their network and files."
  default = {
    okta = {
      display_name  = "Okta MCP"
      argv_template = ["uv", "run", "--directory", "*", "okta-mcp-server"]
      network = {
        hosts = ["acme.okta.com", "*.oktacdn.com"]
      }
    }
  }
}
