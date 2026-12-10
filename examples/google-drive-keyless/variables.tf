variable "profile" {
  type        = string
  description = "Shared-config profile holding the tokens `ferentin login --profile <name>` stashed in the OS keyring. Needs idps:rw, mcp:servers:rw, policy:rw and clients:rw."
  default     = "prod"
}

variable "google_project_id" {
  type        = string
  description = "Google Cloud project that holds the workload identity pool and the service account, for example acme-prod."
}

variable "google_project_number" {
  type        = string
  description = "That project's NUMBER (gcloud projects describe <id> --format='value(projectNumber)'). Google refuses the project id in a workload identity provider name."

  validation {
    condition     = can(regex("^[0-9]{1,20}$", var.google_project_number))
    error_message = "google_project_number is the numeric project number, not the project id."
  }
}

variable "workspace_robot_user" {
  type        = string
  description = "The Google Workspace user the agents act as. Use a dedicated robot account that is shared only the folders the agents need: domain-wide delegation can act as any user in the domain."
}

variable "workspace_delegation_granted" {
  type        = bool
  description = "Set true once a Workspace super admin has authorized the service account for domain-wide delegation (see the delegation_client_id output). The tests, which run Google's whole token chain, wait for it."
  default     = false
}

variable "pool_id" {
  type        = string
  description = "Workload identity pool id. One pool can hold the providers of several Ferentin identities."
  default     = "ferentin"
}

variable "pool_provider_id" {
  type        = string
  description = "Workload identity pool provider id, one per Ferentin identity: its attribute condition admits only that identity."
  default     = "ferentin-drive-reports"
}

variable "service_account_id" {
  type        = string
  description = "Account id of the dedicated service account (6 to 30 characters)."
  default     = "ferentin-drive-reports"
}
