resource "ferentin_mcp_local_server" "reports" {
  display_name  = "Reports MCP"
  argv_template = ["/opt/acme/bin/reports-mcp", "--stdio"]
}

# Run it in the sandbox: it may read the shared templates and write only the
# reports folder. Use "report" first to see what the sandbox would refuse.
resource "ferentin_mcp_local_server_containment" "reports" {
  server_id = ferentin_mcp_local_server.reports.server_id
  mode      = "enforce"
  read      = ["/opt/acme/share/templates"]
  write     = ["~/Documents/Reports"]
}
