# The tenant's MCP governance settings: what the gateway's tools/call checks do
# when they cannot decide, and whether local MCP approvals must pin a version.
#
# One per tenant. Creating this resource adopts the tenant's current settings
# and writes these values over them. `terraform destroy` leaves them in force
# (the platform cannot delete them).
resource "ferentin_mcp_governance_settings" "this" {
  # A policy check that cannot decide refuses the call (the default).
  access_fail_posture = "closed"

  # Output data protection that cannot decide withholds the tool's result.
  # Setting "open" needs the policy:rw scope.
  content_fail_posture = "closed"

  # Approving a local MCP server must name one version of each package, so a
  # later release of `npx -y @acme/server` is a new review rather than
  # approved in advance.
  local_require_version_pin = true
}
