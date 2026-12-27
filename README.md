# <img src="assets/terraform.svg" alt="Terraform logo" width="36" height="41"> Terraform Provider for Ferentin

[![CI](https://github.com/ferentin-net/terraform-provider-ferentin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ferentin-net/terraform-provider-ferentin/actions/workflows/ci.yml)

Manage [Ferentin](https://ferentin.com/) AI access, MCP servers, data protection,
and policies for managed devices with Terraform or OpenTofu.

[Documentation](docs/index.md) · [Examples](examples/) · [Releases](https://github.com/ferentin-net/terraform-provider-ferentin/releases) · [Changelog](CHANGELOG.md)

**Release status:** `v0.1.0` is published on GitHub; registry ingestion failed.
`v0.2.0`, which includes the packaging fix, is being prepared.
Public registry availability is pending. The provider is not yet available through
`terraform init` or `tofu init` from the public registries. To try it before
publication, follow the [local OpenTofu installation instructions](RELEASE.md#use-with-opentofu-before-registry-publication).

## Requirements

- **Terraform 1.11.1+ or OpenTofu 1.11.1+.** Resource credential inputs use
  write-only attributes to keep their values out of plan and state. See the
  [compatibility details](docs/index.md) for the minimum-version rationale.
- A Ferentin tenant and an identity with permission to manage the resources
  in your configuration.
- A Ferentin IaC service account with a client ID and client secret.

Go and source access are only needed when [building the provider](DEVELOPMENT.md).
CI validates configurations with the latest Terraform and OpenTofu releases
and the latest patch in each CLI's 1.11 release line.

## Quick start

The following installation flow applies once the provider is indexed in the
registries. Before publication, use the local installation instructions above.

[Create an IaC client](#create-an-iac-client) in the admin console, then set
its credentials and your tenant ID:

```sh
export FERENTIN_CLIENT_ID="<client-id>"
export FERENTIN_CLIENT_SECRET="<client-secret>"
export FERENTIN_TENANT_ID="<tenant-id>"
```

Create a `main.tf` to register Google Drive from the Ferentin catalog and
grant Engineering access to search and read files. This example uses per-user
Google OAuth: first configure your Google OAuth client for Google Drive in
Ferentin; each caller connects their Google account before using the server.

```hcl
terraform {
  required_version = ">= 1.11.1"

  required_providers {
    ferentin = {
      source  = "ferentin-net/ferentin"
      version = "~> 0.1"
    }
  }
}

provider "ferentin" {}

data "ferentin_mcp_providers" "catalog" {}

locals {
  google_drive = one([
    for p in data.ferentin_mcp_providers.catalog.providers : p.provider_id
    if p.slug == "google-drive"
  ])
}

resource "ferentin_mcp_server" "google_drive" {
  provider_id = local.google_drive
  name        = "google-drive"
  endpoint    = "https://drivemcp.googleapis.com/mcp/v1"

  transport_type         = "streamable_http"
  deployment_mode        = "public"
  upstream_auth_strategy = "oauth2_user"
}

resource "ferentin_mcp_policy" "engineering_drive" {
  name               = "engineering-google-drive"
  provider_instances = [ferentin_mcp_server.google_drive.server_id]

  criteria = [{
    operator = "AND"
    type     = "claims"
    conditions = [{
      field    = "groups"
      operator = "contains"
      value    = jsonencode("Engineering")
    }]
  }]

  effect = {
    type                  = "allow"
    allowed_tools         = ["search_files", "read_file_content"]
    rate_limit_per_minute = 30
  }
}
```

The policy grants callers whose `groups` claim contains `Engineering` access
to the `search_files` and `read_file_content` tools, with a rate limit of 30
calls per minute. Google still enforces each user's file permissions. For
agent access without interactive Google sign-in, see the
[keyless Google Drive example](examples/google-drive-keyless/).

Initialize and review the planned changes:

```sh
terraform init
terraform plan
```

With OpenTofu, use `tofu init` and `tofu plan`. After reviewing the plan, use
`terraform apply` or `tofu apply` to create the server and policy. The provider
renews service-account access tokens automatically.

## Authentication

Use OAuth2 client credentials for Infrastructure as Code (IaC). The provider
obtains and renews access tokens automatically.

### Create an IaC client

1. Open [IaC Clients in the admin console](https://admin.ferentin.net/configuration/admin?tab=iac-clients)
   for your tenant and select **Add IaC Client**.
2. Choose **Terraform** or **OpenTofu**, review the generated **Client ID** and
   **Display Name**, and select **Next**. Use a separate client for each
   environment or pipeline.
3. Under **IaC Role**, choose **Platform operator** (`ferentin.iac.operator`)
   for the MCP server and policy example above. This role can apply platform
   configuration changes, but cannot activate policies or change identity
   settings. A separate plan-only job can use a **Read-only** client.
4. Under **Authentication Method**, select **Client Secret**. Choose an
   **Access Token Lifetime** (the console defaults to one hour), then select
   **Create client**.
5. Copy the full Client ID, including its `iac_` prefix (for example,
   `iac_terraform`), and save the generated client secret when it is shown.
   The secret is shown only once. Set `FERENTIN_CLIENT_ID`,
   `FERENTIN_CLIENT_SECRET`, and `FERENTIN_TENANT_ID` as shown in the quick
   start. In CI, supply the secret through your CI secret store.

<details>
<summary>Show console screenshots</summary>

Choose the IaC tool and client identity:

![Add IaC Client: select Terraform or OpenTofu and review the client identity](assets/screenshots/iac-client-basic-information.png)

Choose the role and Client Secret authentication, then create the client:

![IaC Client role and credentials: Platform operator and Client Secret selected](assets/screenshots/iac-client-role-and-credentials.png)

</details>

The tenant ID lets the provider construct the tenant-specific token endpoint
before requesting its first access token. It can be omitted when an explicit,
tenant-specific `auth_url` is configured; the provider then derives the tenant
from the returned token's `tid` claim.

The same credentials can be set with the `client_id` and `client_secret`
provider attributes. See the [provider reference](docs/index.md) for all
authentication options.

## Resources & data sources

The provider includes **30 resources and 24 data sources**. The
[provider reference](docs/index.md#resources-and-data-sources) links every
resource and data source, including its arguments, examples, and import format.

| Area | What you can manage |
| --- | --- |
| AI gateway | LLM and MCP providers, servers, access policies, routes, and usage limits |
| Managed devices | Device groups, AI-agent approvals, local MCP servers, tool call rules, destination rules, posture, and sandbox settings |
| Data protection | Data protection policies and resource-level Data Access Controls on MCP policies |
| Identity | Workload OAuth clients, cloud workload identity providers, and keyless Google identities |
| Telemetry | OpenTelemetry sinks and routing policies |

## Examples and guides

| Goal | Example | Guide |
| --- | --- | --- |
| Compose multiple resources | [Complete configuration](examples/complete/) | [Provider reference](docs/index.md) |
| Install an MCP server from a card | [MCP server from card](examples/mcp-server-from-card/) | [Resource reference](docs/resources/mcp_server_from_card.md) |
| Approve AI apps on managed devices | [Approved AI](examples/endpoint-approved-ai/) | [Walkthrough](docs/guides/endpoint-approved-ai.md) |
| Govern MCP servers on managed devices | [Endpoint MCP servers](examples/endpoint-mcp-servers/) | [Walkthrough](docs/guides/endpoint-mcp-servers.md) |
| Block risky tool calls | [Tool call guardrails](examples/endpoint-tool-call-guardrails/) | [Walkthrough](docs/guides/endpoint-tool-calls.md) |
| Protect prompts and tool data | [Endpoint data protection](examples/endpoint-data-protection/) | [Walkthrough](docs/guides/endpoint-data-protection.md) |
| Connect Google Drive without a service account key | [Keyless Google Drive](examples/google-drive-keyless/) | [Walkthrough](docs/guides/google-drive-keyless.md) |
| Limit AI agents to specific folders, channels, or records | [Data Access Controls](examples/data-access-controls/) | [Walkthrough](docs/guides/data-access-controls.md) |
| Distribute agent skills to managed devices | [Managed skills](examples/managed-skills/) | [Walkthrough](docs/guides/managed-skills.md) |
| Adopt existing console configuration | [Import existing endpoint policy](examples/endpoint-adopt-existing/) | [Walkthrough](docs/guides/endpoint-adopt-existing.md) |
| Manage a device fleet | [Endpoint fleet](examples/endpoint-fleet/) | [Provider reference](docs/index.md) |

Features require support in the Ferentin platform you connect to. Data Access
Controls requires the tenant's Data Access Controls add-on; see the relevant
resource documentation and [changelog](CHANGELOG.md) for platform prerequisites.

## Environment variables

Common environment variables are listed below. Provider attributes take
precedence when both are set.

| Env var | Provider attribute |
| --- | --- |
| `FERENTIN_ENDPOINT` | `endpoint` *(defaults to `https://api.ferentin.net`)* |
| `FERENTIN_TENANT_ID` | `tenant_id` *(defaults to JWT `tid` claim)* |
| `FERENTIN_CLIENT_ID` | `client_id` |
| `FERENTIN_CLIENT_SECRET` | `client_secret` |

For advanced authentication and TLS settings, see the
[provider configuration reference](docs/index.md#schema).

## Support and security

Report bugs and request features through [GitHub Issues](https://github.com/ferentin-net/terraform-provider-ferentin/issues).
Include the provider and CLI versions, a minimal configuration, and the error
message with credentials removed.

For private vulnerability reports and release-signature verification, see
[SECURITY.md](SECURITY.md). The [public signing key](keys/ferentin-provider-release.asc)
is included in the repository.

## Development and releases

See [DEVELOPMENT.md](DEVELOPMENT.md) for maintainer build instructions and
tests. CI does not run live-platform acceptance tests; run those against
local development with `make testacc-local`.

[RELEASE.md](RELEASE.md) describes the signed draft release process and
registration with both registries. See [RELEASE_NOTES.md](RELEASE_NOTES.md) for
the release being prepared.

## License

[Mozilla Public License 2.0](LICENSE).
