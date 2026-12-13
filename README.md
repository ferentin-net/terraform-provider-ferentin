# Ferentin Provider for Terraform and OpenTofu

[![CI](https://github.com/ferentin-net/terraform-provider-ferentin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ferentin-net/terraform-provider-ferentin/actions/workflows/ci.yml)

Manage [Ferentin](https://ferentin.net) AI access, MCP servers, data protection,
and policies for managed devices with Terraform or OpenTofu.

[Documentation](docs/index.md) · [Examples](examples/) · [Releases](https://github.com/ferentin-net/terraform-provider-ferentin/releases) · [Changelog](CHANGELOG.md)

**Release status:** the first signed release, `v0.1.0`, is being prepared.
Registry registration is pending. The provider is not yet available through
`terraform init` or `tofu init` from the public registries. To try it before
publication, follow the [local installation instructions](DEVELOPMENT.md#build--install-for-local-terraform).

## Requirements

- **Terraform 1.11.1+ or OpenTofu 1.11.1+.** Resource credential inputs use
  write-only attributes to keep their values out of plan and state. See the
  [compatibility details](docs/index.md) for the minimum-version rationale.
- A Ferentin tenant and an identity with permission to manage the resources
  in your configuration.
- The Ferentin CLI for profile authentication, or credentials for one of the
  other modes below.

Go and source access are only needed when [building the provider](DEVELOPMENT.md).
CI validates configurations with the latest Terraform and OpenTofu releases
and the latest patch in each CLI's 1.11 release line.

## Quick start

The following installation flow applies once the provider is indexed in the
registries. Before publication, use the local installation instructions above.

Authenticate with a named Ferentin CLI profile:

```sh
ferentin login --profile prod
```

Create a `main.tf`:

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

provider "ferentin" {
  profile = "prod"
}

resource "ferentin_edge_site" "us_east" {
  site_id   = "prod-us-east-1a"
  site_name = "US East 1A"
}
```

Initialize and review the planned changes:

```sh
terraform init
terraform plan
```

With OpenTofu, use `tofu init` and `tofu plan`. After reviewing the plan, use
`terraform apply` or `tofu apply` to create the site. The provider refreshes
profile tokens automatically and derives the tenant from the access token.

## Authentication

Three mutually exclusive auth modes — pick whichever fits the caller. All three derive `tenant_id` from the JWT's `tid` claim, so production configs rarely set it explicitly.

| Mode | Provider attributes | When to use |
| --- | --- | --- |
| **Shared profile** *(recommended for interactive users)* | `profile`, optional `shared_config_file` | Local development. Reuses the `ferentin` CLI's stored tokens; auto-refreshes via the stored refresh_token. |
| **OAuth2 client_credentials** *(recommended for CI / service accounts)* | `client_id`, `client_secret`, optional `auth_url` | Long-running automation. Mints fresh tokens on demand; refreshes ~60s before expiry. |
| **Pre-minted bearer token** | `token` | Tests, one-off applies, environments that pre-provision a short-lived token. |

Full provider attribute reference at [`docs/index.md`](docs/index.md).

## Resources & data sources

The provider includes **25 resources and 22 data sources**. The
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
| Adopt existing console configuration | [Import existing endpoint policy](examples/endpoint-adopt-existing/) | [Walkthrough](docs/guides/endpoint-adopt-existing.md) |
| Manage a device fleet | [Endpoint fleet](examples/endpoint-fleet/) | [Provider reference](docs/index.md) |

Features require support in the Ferentin platform you connect to. Data Access
Controls requires the tenant's Data Access Controls add-on; see the relevant
resource documentation and [changelog](CHANGELOG.md) for platform prerequisites.

## Environment variables

Every provider-block attribute has a matching env-var fallback. Attribute wins when both are set.

| Env var | Provider attribute |
| --- | --- |
| `FERENTIN_ENDPOINT` | `endpoint` *(defaults to `https://api.ferentin.net`)* |
| `FERENTIN_TENANT_ID` | `tenant_id` *(defaults to JWT `tid` claim)* |
| `FERENTIN_PROFILE` | `profile` |
| `FERENTIN_SHARED_CONFIG_FILE` | `shared_config_file` *(defaults to `~/.ferentin/.ferentin.yaml`)* |
| `FERENTIN_TOKEN` | `token` |
| `FERENTIN_CLIENT_ID` | `client_id` |
| `FERENTIN_CLIENT_SECRET` | `client_secret` |
| `FERENTIN_AUTH_URL` | `auth_url` |
| `FERENTIN_INSECURE_SKIP_VERIFY` | `insecure_skip_verify` |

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
