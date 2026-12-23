# Distribute agent skills to managed devices: upload every skill folder under
# skills/, and send each one to the device groups that should have it.
#
# `terraform apply` uploads a new version as a DRAFT. It reaches devices only
# after a person other than the uploader approves it in the admin console, which
# Terraform cannot do for you. No second apply is needed after the approval.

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
  # Needs `skills:r`, `skills:rw` and `skills:distribute`, which the built-in
  # ferentin.iac.* roles do not hold, and `devices:groups:rw`.
  profile = var.profile
}

resource "ferentin_device_group" "team" {
  for_each = toset(flatten([for s in var.skills : s.device_groups]))

  name = each.value
}

# One skill per folder. Editing any file in a folder plans its next version,
# and `files` in the plan lists everything that would be uploaded.
resource "ferentin_managed_skill" "this" {
  for_each = var.skills

  source_dir = "${path.module}/skills/${each.key}"
}

# With no version_id, the assignment follows the latest approved version, so
# approving a version is what rolls it out.
resource "ferentin_managed_skill_assignment" "this" {
  for_each = var.skills

  skill_id         = ferentin_managed_skill.this[each.key].skill_id
  agents           = each.value.agents
  device_group_ids = [for g in each.value.device_groups : ferentin_device_group.team[g].group_id]
}

output "waiting_for_review" {
  description = "Skills whose uploaded version still needs approval in the admin console."
  value = {
    for k, s in ferentin_managed_skill.this : k => "version ${s.version_number}" if s.status == "draft"
  }
}

output "on_devices" {
  description = "The version number each skill's devices are sent now. Null until a version is approved."
  value       = { for k, a in ferentin_managed_skill_assignment.this : k => a.resolved_version_number }
}
