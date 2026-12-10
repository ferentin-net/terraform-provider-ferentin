# Runs a keyless Google identity's whole token chain and fails the apply with
# the failing step when Google refuses it. A pass resumes the servers a
# privileged change paused. Each plan runs the test again.

variable "drive_identity_id" {
  type        = string
  description = "In a real config this is `ferentin_gcp_workload_identity.<name>.identity_id`."
}

data "ferentin_gcp_workload_identity_test" "drive" {
  identity_id = var.drive_identity_id

  # In a real config, add depends_on on the workload identity pool provider
  # and the service account IAM binding, so the test runs after them.

  lifecycle {
    postcondition {
      condition     = self.ok
      error_message = "Failed at ${coalesce(self.failed_hop, "an unknown step")}: ${coalesce(self.error, "no detail")}"
    }
  }
}
