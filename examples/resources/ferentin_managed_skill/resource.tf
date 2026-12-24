# A folder in this repository that holds SKILL.md. Editing any file in it
# plans a new version, which waits for approval in the admin console.
resource "ferentin_managed_skill" "release_notes" {
  source_dir = "${path.module}/skills/release-notes"
  note       = "House style for the 2027 releases"
}

# Send it to a device group. With no version_id, approving a version is what
# rolls it out.
resource "ferentin_device_group" "engineering" {
  name = "Engineering"
}

resource "ferentin_managed_skill_assignment" "release_notes" {
  skill_id         = ferentin_managed_skill.release_notes.skill_id
  agents           = ["claude_code", "codex"]
  device_group_ids = [ferentin_device_group.engineering.group_id]
}

output "release_notes_review" {
  value = "version ${ferentin_managed_skill.release_notes.version_number}: ${ferentin_managed_skill.release_notes.status}"
}
