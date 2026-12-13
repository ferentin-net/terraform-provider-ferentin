---
page_title: "Connect Google Drive without a key"
subcategory: "Guides"
description: |-
  Add Google Drive from the Ferentin catalog for AI agents that run as service accounts, with a keyless Google identity in place of a service account key.
---

# Connect Google Drive without a key

An AI agent that runs on its own, with no person signed in, cannot use Google Drive's per-user OAuth. The usual answer is a service account key, which is a long-lived secret. A keyless Google identity replaces it: Ferentin signs a two-minute assertion as your tenant's own issuer, and Google exchanges it for a Drive token through Workload Identity Federation. No Google key or secret exists anywhere.

This guide adds the Google Drive server from the Ferentin catalog for one agent, reading Drive as one Workspace robot user. The configuration is the [`google-drive-keyless`](https://github.com/ferentin-net/terraform-provider-ferentin/tree/main/examples/google-drive-keyless) example.

## How a token is made

1. Ferentin signs an assertion as your tenant's keyless Google issuer (`<Ferentin auth URL>/tenant/<tenant id>/google-wif`, the identity's `setup.issuer`), which signs nothing else.
2. Google's STS checks it against a workload identity pool provider that trusts that issuer, and only this identity's subject.
3. IAM Credentials signs a delegation request as a service account dedicated to this identity.
4. Google's token endpoint issues a Drive token for the Workspace robot user.

Drive sees the robot user. The agent reaches what that user is shared, through the read tools the catalog names, and nothing else.

## Before you start

- A Ferentin release whose Google Drive catalog entry offers keyless access. On an earlier one the identity is refused: "Every allowed provider must be a Google MCP server from the platform catalog that supports keyless Google access."
- A provider configured for the tenant with `idps:rw` (the identity), `mcp:servers:rw` and `policy:rw` (the server and its caller policy) and `clients:rw` (the agent). See the [provider overview](../index.md).
- Google Cloud credentials that can enable APIs and create service accounts, custom roles and workload identity pools in one project. You need the project's id and its **number**.
- A Workspace robot user, shared only the folders the agents need, and a Workspace super admin for one step in the Admin console.

## 1. The Ferentin identity

```hcl
resource "ferentin_gcp_workload_identity" "drive" {
  name                  = "Google Drive reports robot"
  wif_provider          = "//iam.googleapis.com/projects/${var.google_project_number}/locations/global/workloadIdentityPools/ferentin/providers/ferentin-drive-reports"
  service_account_email = google_service_account.drive.email

  mode        = "domain_delegation"
  dwd_subject = var.workspace_robot_user

  scope_ceiling        = ["https://www.googleapis.com/auth/drive.readonly"]
  allowed_provider_ids = [local.google_drive.provider_id]
}
```

- `wif_provider` names the pool provider you create in step 2. It is built from its parts because the provider needs this identity's issuer and subject first.
- `mode = "domain_delegation"` is the mode for Drive, Docs, Sheets and Slides: a service account's own token cannot read them. `service_account` is for Google Cloud servers such as BigQuery.
- `scope_ceiling` is the most any server using the identity may ask for. Keep it read-only.
- `allowed_provider_ids` names the catalog entries whose servers may use the identity. Look them up by slug in `data.ferentin_mcp_providers`.

The identity's `setup` attribute holds what Google Cloud must name: `issuer`, `attribute_condition`, `principal`, `audience` and `subject`.

## 2. Google Cloud

Enable `iam`, `iamcredentials`, `sts`, `drive` and `drivemcp` on the project, then create:

| Resource | Setting |
| --- | --- |
| `google_service_account` | One for this identity alone. It holds no key. |
| `google_iam_workload_identity_pool_provider` | `oidc.issuer_uri = setup.issuer`, `attribute_mapping = { "google.subject" = "assertion.sub" }`, `attribute_condition = setup.attribute_condition`. Do not upload a JWKS: Google reads the issuer's keys from its discovery document, and an uploaded set breaks when Ferentin rotates its key. |
| `google_project_iam_custom_role` | Only `iam.serviceAccounts.signJwt`. |
| `google_service_account_iam_member` | That role on the service account, for `member = setup.principal`. One principal, never a `principalSet`, and never `roles/iam.workloadIdentityUser` or Service Account Token Creator in this mode. |

The attribute condition admits only this identity's assertions, so give each identity its own pool provider. One pool can hold several.

## 3. Domain-wide delegation

A Workspace super admin opens **Admin console > Security > Access and data control > API controls > Domain-wide delegation > Add new**, and enters:

- **Client ID**: the service account's unique id (the example's `delegation_client_id` output).
- **OAuth scopes**: the identity's `scope_ceiling`, and nothing more (`delegation_scopes`).

Domain-wide delegation lets the service account act as any user in the domain within those scopes. That is why the scopes are read-only, why the identity names one robot user, and why only Ferentin's issuer, through one pool provider, can reach the service account.

## 4. The agent that calls the server

```hcl
resource "ferentin_ai_agent" "reports" {
  name             = "drive-reports-agent"
  agent_platform   = "claude"
  application_type = "SERVICE"

  scopes      = ["mcp"]
  grant_types = ["client_credentials"]

  token_endpoint_auth_method = "client_secret_basic"
}
```

Every caller of the server shares the robot user's Google token, so the platform admits only agents whose sole grant is `client_credentials`. A client a person signs in with is refused.

## 5. The MCP server

```hcl
resource "ferentin_mcp_server" "drive" {
  provider_id = local.google_drive.provider_id
  name        = "google-drive-reports"
  endpoint    = "https://drivemcp.googleapis.com/mcp/v1"

  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = ferentin_gcp_workload_identity.drive.identity_id
  callers                  = [ferentin_ai_agent.reports.client_id]
}
```

- `endpoint` must be the catalog's own Google URL. The token goes nowhere else.
- The server admits only named service accounts (`named_callers_required`, on by default for `google_wif`; `named_callers_required = false` turns it off in either identity mode, with `policy:rw`). The create writes an MCP policy of the server's own, `Named callers: google-drive-reports (<id prefix>)`. It admits only the agents in `callers`, and only to the read tools the catalog names. Write tools stay off even if Google adds new ones.
- The server asks Google for the catalog's default scopes (`drive.readonly`). Set `upstream_scopes_override` to ask for other catalog scopes within the identity's ceiling.

## 6. Test, which also resumes the server

A new identity, and a server newly attached to one, stay paused until a test passes. Two data sources run the tests and expose the result:

```hcl
data "ferentin_gcp_workload_identity_test" "drive" {
  identity_id = ferentin_gcp_workload_identity.drive.identity_id
  depends_on  = [google_iam_workload_identity_pool_provider.drive, google_service_account_iam_member.ferentin]

  lifecycle {
    postcondition {
      condition     = self.ok
      error_message = "Failed at ${coalesce(self.failed_hop, "an unknown step")}: ${coalesce(self.error, "no detail")}"
    }
  }
}

data "ferentin_mcp_server_google_wif_test" "drive" {
  server_id  = ferentin_mcp_server.drive.server_id
  depends_on = [data.ferentin_gcp_workload_identity_test.drive]
  # the same postcondition
}
```

The test needs the delegation from step 3, so the example applies twice: once to create everything, and again with `workspace_delegation_granted = true` after the super admin's step. IAM changes take a few minutes to reach Google's token service; a test that fails at `google_iam` straight after the first apply usually passes on the next.

Each plan runs the tests again and mints a token, which is never returned. The server's test proves the token chain, not access to a file: run one read through the agent to confirm the robot user is shared what it needs.

| `failed_hop` | Where to look |
| --- | --- |
| `wif_assertion` | Ferentin refused to sign: the identity is disabled, or `error_code` names the signer's reason. |
| `google_sts` | The pool provider: its issuer URI, its attribute condition, the project number in `wif_provider`, or the provider is disabled. "Error connecting to the given credential's issuer" means Google could not reach the issuer. |
| `google_iam` | The binding: the principal, the custom role, or IAM has not propagated yet. |
| `google_token` | Domain-wide delegation: the client id is not authorized, or not for these scopes, or the robot user does not exist. |

## Changing it later

- **Narrowing** the identity's `scope_ceiling` or `allowed_provider_ids` applies at once.
- **Privileged changes** pause every server using the identity until its test passes again: the provider, the audience override, the service account, the mode, the robot user, an added scope or an added catalog entry. The plan refuses them and lists the servers and agents affected until you set `confirm_privileged_change = true`. Remove it after the apply.
- **Who may call** a server is its own MCP policy after create. Edit that policy (import it as a `ferentin_mcp_policy` to manage it here); changing `callers` on an existing server is refused at plan. Every enabled, enforcing policy that grants the server (deny and `report_only` ones do not) must name its callers, or the platform refuses the policy.
- **Docs, Sheets and Slides** can share the identity: add their catalog entries to `allowed_provider_ids` (a privileged change), their scopes to the ceiling and the delegation, and one server for each.
- **One folder** rather than everything the robot user can see: narrow the server with [Data Access Controls](data-access-controls.md).

## The whole configuration

```terraform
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
  required_version = ">= 1.11.1"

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
  callers = [ferentin_ai_agent.reports.client_id]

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
```
