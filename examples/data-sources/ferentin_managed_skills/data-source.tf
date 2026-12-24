# Every managed skill, with the ID an import block takes.
data "ferentin_managed_skills" "all" {}

output "skills_to_import" {
  value = { for s in data.ferentin_managed_skills.all.skills : s.name => s.import_id }
}
