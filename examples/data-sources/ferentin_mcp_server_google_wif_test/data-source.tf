# A new google_wif server serves no call until its own test has passed once.
# The test ends at the Google token, not at a tool call.

variable "drive_server_id" {
  type        = string
  description = "In a real config this is `ferentin_mcp_server.<name>.server_id`."
}

data "ferentin_mcp_server_google_wif_test" "drive" {
  server_id = var.drive_server_id

  lifecycle {
    postcondition {
      condition     = self.ok
      error_message = "Failed at ${coalesce(self.failed_hop, "an unknown step")}: ${coalesce(self.error, "no detail")}"
    }
  }
}

output "drive_server_test_hops_ms" {
  value = data.ferentin_mcp_server_google_wif_test.drive.hop_durations_ms
}
