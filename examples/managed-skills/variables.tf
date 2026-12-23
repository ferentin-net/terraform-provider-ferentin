variable "profile" {
  type        = string
  description = "Shared-config profile holding the tokens `ferentin login --profile <name>` stashed in the OS keyring."
  default     = "prod"
}

variable "skills" {
  type = map(object({
    # Names of the device groups that get the skill. This config creates them.
    device_groups = list(string)
    agents        = optional(list(string), ["claude_code", "codex"])
  }))
  description = "The skills to distribute, keyed by folder name under skills/."

  default = {
    release-notes = {
      device_groups = ["Engineering"]
    }
    incident-summary = {
      device_groups = ["Engineering", "Support"]
      agents        = ["claude_code"]
    }
  }

  validation {
    condition     = alltrue([for s in var.skills : length(s.device_groups) > 0])
    error_message = "Each skill needs at least one device group."
  }
}
