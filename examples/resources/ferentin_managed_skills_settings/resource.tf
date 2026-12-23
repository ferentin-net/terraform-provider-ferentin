# Managed devices may use only the skills assigned to them. This applies to
# every device in the tenant, so assign the skills people need first.
# Destroying the resource leaves the lock on: apply `false` to turn it off.
resource "ferentin_managed_skills_settings" "this" {
  approved_only = true
}
