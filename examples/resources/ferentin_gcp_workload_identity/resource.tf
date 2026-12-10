# A keyless Google identity for Google Drive, acting as one Workspace robot
# user by domain-wide delegation. The full setup, Google Cloud side included,
# is the google-drive-keyless example.
data "ferentin_mcp_providers" "catalog" {}

locals {
  google_drive = { for p in data.ferentin_mcp_providers.catalog.providers : p.slug => p }["google-drive"]
}

resource "ferentin_gcp_workload_identity" "drive" {
  name                  = "Google Drive reports robot"
  wif_provider          = "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/ferentin/providers/ferentin-drive-reports"
  service_account_email = "ferentin-drive-reports@acme-prod.iam.gserviceaccount.com"

  mode        = "domain_delegation"
  dwd_subject = "drive-robot@acme.example"

  scope_ceiling        = ["https://www.googleapis.com/auth/drive.readonly"]
  allowed_provider_ids = [local.google_drive.provider_id]
}

# What the workload identity pool provider and the IAM binding must name.
output "issuer" {
  value = ferentin_gcp_workload_identity.drive.setup.issuer
}

output "attribute_condition" {
  value = ferentin_gcp_workload_identity.drive.setup.attribute_condition
}

output "principal" {
  value = ferentin_gcp_workload_identity.drive.setup.principal
}
