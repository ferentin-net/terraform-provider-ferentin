data "ferentin_slack_workspaces" "all" {}

output "connected_workspaces" {
  value = { for w in data.ferentin_slack_workspaces.all.workspaces : w.name => w.id if w.connected }
}
