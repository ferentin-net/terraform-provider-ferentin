data "ferentin_managed_skills" "all" {}

data "ferentin_managed_skill_versions" "release_notes" {
  skill_id = one([for s in data.ferentin_managed_skills.all.skills : s.skill_id if s.name == "release-notes"])
}

# Drafts that are waiting for a reviewer, and what approving each one takes.
output "waiting_for_review" {
  value = {
    for v in data.ferentin_managed_skill_versions.release_notes.versions :
    v.version_number => v.approval_requirement if v.status == "draft"
  }
}
