resource "ferentin_mcp_local_server" "okta" {
  display_name  = "Okta MCP"
  argv_template = ["uv", "run", "--directory", "*", "okta-mcp-server"]
}

# Start with "report": nothing is dropped, and the console shows what would
# have been. Switch to "enforce" once the list is complete.
resource "ferentin_mcp_local_server_network" "okta" {
  server_id = ferentin_mcp_local_server.okta.server_id
  mode      = "report"
  hosts     = ["acme.okta.com", "*.oktacdn.com"]
  reason    = "Okta API only"
}
