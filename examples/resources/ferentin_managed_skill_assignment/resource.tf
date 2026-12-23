data "ferentin_managed_skills" "all" {}

locals {
  skill_ids = { for s in data.ferentin_managed_skills.all.skills : s.name => s.skill_id }
}

resource "ferentin_device_group" "engineering" {
  name = "Engineering"
}

resource "ferentin_device_group" "finance" {
  name = "Finance"
}

# Follow the latest approved version.
resource "ferentin_managed_skill_assignment" "engineering" {
  skill_id         = local.skill_ids["release-notes"]
  agents           = ["claude_code", "codex"]
  device_group_ids = [ferentin_device_group.engineering.group_id]
}

# Stay on one approved version. Approving a later one changes nothing here.
data "ferentin_managed_skill_versions" "release_notes" {
  skill_id = local.skill_ids["release-notes"]
}

resource "ferentin_managed_skill_assignment" "finance" {
  skill_id = local.skill_ids["release-notes"]
  version_id = one([
    for v in data.ferentin_managed_skill_versions.release_notes.versions : v.version_id
    if v.version_number == 3 && v.status == "approved"
  ])
  agents           = ["claude_code"]
  device_group_ids = [ferentin_device_group.finance.group_id]
}
