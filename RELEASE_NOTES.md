<!-- The release workflow fills in the source and run placeholders below. -->
# Ferentin Provider v0.2.0

This release adds managed skills, limits for local MCP servers, keyless
Vertex AI and three recording settings for managed devices. It also includes
the v0.1.1 packaging fix for the Terraform Registry. It has 30 resources and
24 data sources for managing a Ferentin tenant with Terraform and OpenTofu.

## New in this release

- **Managed skills:** upload a skill folder, assign it to device groups and
  turn on the approved-skills-only lock.
- **Local MCP servers:** set network and sandbox limits for each server.
- **Vertex AI without a stored key:** connect an LLM provider through a Google
  workload identity.
- **Recording settings on `ferentin_endpoint_policy_settings`:**
  `agent_flow_recording`, `mcp_server_destination_recording` and
  `browser_destination_recording`.

## Fixed

- Creating an agent approval or a sandbox policy no longer overwrites one that
  someone saved in the console during the apply. The create fails, leaves the
  saved one unchanged and says to import it.
- Changing `model_constraints` on `ferentin_llm_provider` no longer erases the
  provider's other stored options.
- The docs and examples used endpoint catalog slugs that do not exist, so a rule
  copied from them matches nothing. **Check your own rules** for
  `catalog_slug = "openai"` or `"anthropic"`.

## Before you upgrade

- `service_account_key` on a Vertex AI provider now fails the plan. The
  platform never stored that key.
- Some platform updates change what an existing configuration does, whichever
  provider version you use. Read
  [Platform changes](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/CHANGELOG.md#020---2026-12-27)
  in the changelog.
- New settings need a Ferentin platform, and for device settings a Ferentin
  Endpoint release, that supports them. On an older platform the overwrite
  described above can still happen.

## Included

- LLM and MCP providers, servers, access policies, routes, and usage limits.
- Policies for managed devices: AI-agent approvals, local MCP servers, tool
  call rules, destination rules, sandbox settings, managed skills, and device groups.
- Data protection policies and Data Access Controls for supported MCP servers.
- Workload OAuth clients, identity providers, and keyless Google identities.
- OpenTelemetry sinks and routing policies.
- Resource import, catalog lookups, and working examples with scenario guides.

## Requirements

- Terraform 1.11.1 or later, or OpenTofu 1.11.1 or later.
- A Ferentin tenant and credentials with permission to manage the selected resources.
- Matching Ferentin platform features for the resources you use; Data Access
  Controls requires the tenant's Data Access Controls add-on.

Resource credential inputs use write-only attributes. Use a Ferentin IaC
client ID and client secret to authenticate; see the
[IaC client setup instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/README.md#create-an-iac-client).

## Installation status

Registry indexing of this version is pending. The provider source address will be
`ferentin-net/ferentin` in both registries once indexed. Until then, use the
[local OpenTofu mirror instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/RELEASE.md#use-with-opentofu-before-registry-publication).

## Verify downloads

The release includes platform ZIPs, a protocol 6 manifest, SHA-256 checksums,
a per-platform SPDX JSON dependency inventory, and a detached GPG signature
covering the archives and manifest through the Registry checksum list.
Inventories are verified separately using Sigstore provenance.
A Sigstore provenance bundle connects the release artifacts to their GitHub
Actions workflow and source commit. These provide verification evidence,
not a guarantee that software is free of malware.

| Asset | Purpose |
| --- | --- |
| `terraform-provider-ferentin_0.2.0_<os>_<arch>.zip` | Provider package for your operating system and CPU |
| `*.zip.sbom.spdx.json` | SPDX dependency inventory for the matching package |
| `terraform-provider-ferentin_0.2.0_manifest.json` | Provider protocol metadata |
| `terraform-provider-ferentin_0.2.0_SHA256SUMS` | SHA-256 hashes covering only every ZIP and the manifest |
| `terraform-provider-ferentin_0.2.0_SHA256SUMS.sig` | GPG signature over the checksum list |
| `v0.2.0.provenance.sigstore.json` | Sigstore bundle connecting the assets to the release build |

Signing-key fingerprint: `98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2`.
Use the [public signing key](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/keys/ferentin-provider-release.asc)
and follow the [signature and checksum verification instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/SECURITY.md#verifying-a-release).

Verify provenance for the downloaded Mac ARM64 package (substitute your
platform's filename as needed):

```sh
gh attestation verify terraform-provider-ferentin_0.2.0_darwin_arm64.zip \
  --bundle v0.2.0.provenance.sigstore.json \
  --repo ferentin-net/terraform-provider-ferentin \
  --signer-workflow ferentin-net/terraform-provider-ferentin/.github/workflows/release.yml \
  --source-ref refs/tags/v0.2.0 \
  --source-digest @@SOURCE_SHA@@
```

Verify the `.zip.sbom.spdx.json` file with the same command before relying on
its inventory. See [what verification establishes and its limits](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/SECURITY.md#what-release-verification-establishes).

## Source and validation

- [Release source commit](https://github.com/ferentin-net/terraform-provider-ferentin/commit/@@SOURCE_SHA@@)
- [Release build and provenance workflow](@@RELEASE_RUN_URL@@)
- [CI results](https://github.com/ferentin-net/terraform-provider-ferentin/commit/@@SOURCE_SHA@@/checks)
- [Full changelog](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.2.0/CHANGELOG.md)

CI checks Terraform and OpenTofu compatibility, unit tests, formatting,
documentation, lint, and reachable dependency vulnerabilities. Live-platform
acceptance tests are separate and are not part of that CI gate.
