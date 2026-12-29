# The only connected workspace.
data "ferentin_slack_workspace" "main" {}

# One of several, by the id Slack never changes.
data "ferentin_slack_workspace" "emea" {
  slack_team_id = "T0123ABCD"
}

output "slack_workspace_id" {
  value = data.ferentin_slack_workspace.main.id
}
