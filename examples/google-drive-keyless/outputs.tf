# For the Workspace super admin: Admin console > Security > Access and data
# control > API controls > Domain-wide delegation > Add new.
output "delegation_client_id" {
  description = "Client ID to authorize for domain-wide delegation."
  value       = google_service_account.drive.unique_id
}

output "delegation_scopes" {
  description = "The OAuth scopes to authorize with it. Authorize no more than these."
  value       = join(",", ferentin_gcp_workload_identity.drive.scope_ceiling)
}

output "server_url" {
  description = "The URL the agent connects to."
  value       = ferentin_mcp_server.drive.client_facing_url
}

output "agent_client_id" {
  description = "The agent's client id. It signs in with the client_credentials grant."
  value       = ferentin_ai_agent.reports.client_id
}

output "agent_client_secret" {
  description = "Only returned on create: capture it on the first apply."
  value       = ferentin_ai_agent.reports.client_secret
  sensitive   = true
}
