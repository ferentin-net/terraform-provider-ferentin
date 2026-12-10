# Google Drive from the Ferentin catalog, for AI agents that run as service
# accounts, with no Google key anywhere.
#
# Ferentin mints each Google token through a keyless Google identity: it signs
# a two-minute assertion as the tenant's own issuer, Google's STS exchanges it
# through a workload identity pool that trusts only that identity, IAM
# Credentials signs a delegation request as a dedicated service account, and
# Google issues a Drive token for one Workspace robot user. Drive sees that
# user, so the agents reach what the robot user is shared, read-only.
#
# Order of operations:
#   1. terraform apply. Creates both halves and the server. The server stays
#      paused: no test has passed yet.
#   2. A Workspace super admin authorizes the service account for domain-wide
#      delegation (the delegation_client_id and delegation_scopes outputs).
#   3. terraform apply -var workspace_delegation_granted=true. Runs the
#      identity's test, then the server's; a pass resumes the server. IAM
#      changes take a few minutes to reach Google's token service, so a test
#      run straight after step 1 can fail at google_iam; apply again.
#
# Requires a Ferentin release whose Google Drive catalog entry offers keyless
# access. Until then the identity is refused: "Every allowed provider must be a
# Google MCP server from the platform catalog that supports keyless Google
# access."

terraform {
  required_version = ">= 1.11"

  required_providers {
    ferentin = {
      source  = "ferentin-net/ferentin"
      version = "~> 0.1"
    }
    google = {
      source  = "hashicorp/google"
      version = "~> 8.0"
    }
  }
}

provider "ferentin" {
  # endpoint + tenant_id auto-default. See the README for auth options.
  profile = var.profile
}

provider "google" {
  project = var.google_project_id
}

locals {
  drive_readonly = "https://www.googleapis.com/auth/drive.readonly"
}

# --- 1. The Google Drive entry in the Ferentin catalog ---------------------

data "ferentin_mcp_providers" "catalog" {}

locals {
  catalog_by_slug = { for p in data.ferentin_mcp_providers.catalog.providers : p.slug => p }
  google_drive    = local.catalog_by_slug["google-drive"]
}

# --- 2. The Google Cloud half: APIs, service account, pool -----------------

resource "google_project_service" "apis" {
  for_each = toset([
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",
    "sts.googleapis.com",
    "drive.googleapis.com",
    "drivemcp.googleapis.com",
  ])
  service            = each.key
  disable_on_destroy = false
}

# A service account for this identity alone.
resource "google_service_account" "drive" {
  account_id   = var.service_account_id
  display_name = "Ferentin keyless Google Drive"
  description  = "Acts as ${var.workspace_robot_user} for Ferentin agents, by domain-wide delegation. Holds no key."
}

# --- 3. The Ferentin identity ----------------------------------------------

resource "ferentin_gcp_workload_identity" "drive" {
  name        = "Google Drive reports robot"
  description = "Read-only Drive access as ${var.workspace_robot_user}"

  # The pool provider below. Built from its parts, because the provider needs
  # this identity's issuer and subject before it can be created.
  wif_provider          = "//iam.googleapis.com/projects/${var.google_project_number}/locations/global/workloadIdentityPools/${var.pool_id}/providers/${var.pool_provider_id}"
  service_account_email = google_service_account.drive.email

  # Drive, Docs, Sheets and Slides need a Workspace user: a service account's
  # own token cannot read them.
  mode        = "domain_delegation"
  dwd_subject = var.workspace_robot_user

  # The most any server using the identity may ask for. Read-only.
  scope_ceiling        = [local.drive_readonly]
  allowed_provider_ids = [local.google_drive.provider_id]
}

locals {
  setup = ferentin_gcp_workload_identity.drive.setup
}

# Trusts the tenant's Ferentin issuer, and through its attribute condition
# only this identity's assertions. Google fetches the issuer's keys from its
# discovery document: do not upload a JWKS, or key rotation breaks it.
resource "google_iam_workload_identity_pool" "ferentin" {
  workload_identity_pool_id = var.pool_id
  display_name              = "Ferentin"
  description               = "Ferentin keyless Google identities"

  depends_on = [google_project_service.apis]
}

resource "google_iam_workload_identity_pool_provider" "drive" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.ferentin.workload_identity_pool_id
  workload_identity_pool_provider_id = var.pool_provider_id
  display_name                       = "Ferentin Drive reports"

  attribute_mapping = {
    "google.subject" = "assertion.sub"
  }
  attribute_condition = local.setup.attribute_condition

  oidc {
    issuer_uri = local.setup.issuer
    # No allowed_audiences: Google then accepts its default audience for this
    # provider, which is what Ferentin sends (setup.audience). Set it only with
    # jwt_audience_override, to that value.
  }
}

# Domain-wide delegation needs signJwt on the service account and nothing
# else: not roles/iam.workloadIdentityUser, not Service Account Token Creator.
resource "google_project_iam_custom_role" "sign_jwt" {
  role_id     = "ferentinSignJwt"
  title       = "Ferentin keyless delegation"
  description = "Signs the delegation assertion for a Ferentin keyless Google identity"
  permissions = ["iam.serviceAccounts.signJwt"]
}

# One principal: this identity's subject. Never a principalSet.
resource "google_service_account_iam_member" "ferentin" {
  service_account_id = google_service_account.drive.name
  role               = google_project_iam_custom_role.sign_jwt.name
  member             = local.setup.principal
}

# --- 4. Who may call the server --------------------------------------------

# An agent that signs in as itself. A google_wif server admits only clients
# whose sole grant is client_credentials: the Google token is shared by every
# caller, so no person's session may reach it.
resource "ferentin_ai_agent" "reports" {
  name             = "drive-reports-agent"
  agent_platform   = "claude"
  application_type = "SERVICE"

  scopes      = ["mcp"]
  grant_types = ["client_credentials"]

  token_endpoint_auth_method = "client_secret_basic"
  active                     = true
}

# --- 5. The MCP server ------------------------------------------------------

resource "ferentin_mcp_server" "drive" {
  provider_id  = local.google_drive.provider_id
  name         = "google-drive-reports"
  display_name = "Google Drive (reports robot)"

  # The catalog card's own URL. A google_wif server goes nowhere else.
  endpoint = "https://drivemcp.googleapis.com/mcp/v1"

  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = ferentin_gcp_workload_identity.drive.identity_id

  # Read at create only: the platform writes them into an MCP policy of the
  # server's own, which grants only the read tools the catalog card names.
  google_wif_callers = [ferentin_ai_agent.reports.client_id]

  # Scopes default to the card's (drive.readonly). To ask for fewer or other
  # card scopes, set upstream_scopes_override, within scope_ceiling.
}

# --- 6. Tests: they run Google's whole token chain -------------------------

data "ferentin_gcp_workload_identity_test" "drive" {
  count       = var.workspace_delegation_granted ? 1 : 0
  identity_id = ferentin_gcp_workload_identity.drive.identity_id

  depends_on = [
    google_iam_workload_identity_pool_provider.drive,
    google_service_account_iam_member.ferentin,
  ]

  lifecycle {
    postcondition {
      condition     = self.ok
      error_message = "The keyless Google identity failed at ${coalesce(self.failed_hop, "an unknown step")}: ${coalesce(self.error, "no detail")}"
    }
  }
}

# A pass resumes the server, which a new identity attachment pauses.
data "ferentin_mcp_server_google_wif_test" "drive" {
  count     = var.workspace_delegation_granted ? 1 : 0
  server_id = ferentin_mcp_server.drive.server_id

  depends_on = [data.ferentin_gcp_workload_identity_test.drive]

  lifecycle {
    postcondition {
      condition     = self.ok
      error_message = "The Google Drive server's test failed at ${coalesce(self.failed_hop, "an unknown step")}: ${coalesce(self.error, "no detail")}"
    }
  }
}
