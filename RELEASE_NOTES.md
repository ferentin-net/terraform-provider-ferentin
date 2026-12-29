<!-- The release workflow fills in the source and run placeholders below. -->
# Ferentin Provider v0.3.0

This release adds alert settings, budget alerts on usage policies and a lookup
for connected Slack workspaces. It has 31 resources and 26 data sources for
managing a Ferentin tenant with Terraform and OpenTofu.

## New in this release

- **Alert settings:** `ferentin_alert_settings` sets which alerts administrators
  get, how soon and in which Slack channels and email addresses. It manages only
  what you set, down to a single alert.
- **Budget alerts:** `alert_config` on `ferentin_usage_policy` sets the
  percentages of a daily budget for model calls that raise an alert. The plan
  warns when a policy could never raise one.
- **Slack workspaces:** `ferentin_slack_workspace` finds the workspace an alert
  channel needs, and `ferentin_slack_workspaces` lists them all.

## Before you upgrade

- Existing configurations plan no change. Alerts and channels set in the console
  are kept until a configuration sets them.
- `ferentin_alert_settings` needs the Business plan or above and a Ferentin
  platform with alert settings. Creating it writes what you set over the values
  in the console, including the whole shared channel list.
- Only a tenant administrator can change `channels` and `tell_administrators`.
  A service account can manage `deliveries` and `source_channels`, and needs
  `spend:rw` for spend alerts, which the built-in `ferentin.iac.*` roles do not
  hold.
- Destroying `ferentin_alert_settings` leaves the settings in force.

## Included

- LLM and MCP providers, servers, access policies, routes, and usage limits.
- Alert settings for administrators, with budget alerts on usage policies.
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
[IaC client setup instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/README.md#create-an-iac-client).

## Installation status

Install from the Terraform or OpenTofu registry with the source address
`ferentin-net/ferentin`. A registry can take a while to list a new version. Until
it does, use the
[local OpenTofu mirror instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/RELEASE.md#use-with-opentofu-before-registry-publication).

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
| `terraform-provider-ferentin_0.3.0_<os>_<arch>.zip` | Provider package for your operating system and CPU |
| `*.zip.sbom.spdx.json` | SPDX dependency inventory for the matching package |
| `terraform-provider-ferentin_0.3.0_manifest.json` | Provider protocol metadata |
| `terraform-provider-ferentin_0.3.0_SHA256SUMS` | SHA-256 hashes covering only every ZIP and the manifest |
| `terraform-provider-ferentin_0.3.0_SHA256SUMS.sig` | GPG signature over the checksum list |
| `v0.3.0.provenance.sigstore.json` | Sigstore bundle connecting the assets to the release build |

Signing-key fingerprint: `98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2`.
Use the [public signing key](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/keys/ferentin-provider-release.asc)
and follow the [signature and checksum verification instructions](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/SECURITY.md#verifying-a-release).

Verify provenance for the downloaded Mac ARM64 package (substitute your
platform's filename as needed):

```sh
gh attestation verify terraform-provider-ferentin_0.3.0_darwin_arm64.zip \
  --bundle v0.3.0.provenance.sigstore.json \
  --repo ferentin-net/terraform-provider-ferentin \
  --signer-workflow ferentin-net/terraform-provider-ferentin/.github/workflows/release.yml \
  --source-ref refs/tags/v0.3.0 \
  --source-digest @@SOURCE_SHA@@
```

Verify the `.zip.sbom.spdx.json` file with the same command before relying on
its inventory. See [what verification establishes and its limits](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/SECURITY.md#what-release-verification-establishes).

## Source and validation

- [Release source commit](https://github.com/ferentin-net/terraform-provider-ferentin/commit/@@SOURCE_SHA@@)
- [Release build and provenance workflow](@@RELEASE_RUN_URL@@)
- [CI results](https://github.com/ferentin-net/terraform-provider-ferentin/commit/@@SOURCE_SHA@@/checks)
- [Full changelog](https://github.com/ferentin-net/terraform-provider-ferentin/blob/v0.3.0/CHANGELOG.md)

CI checks Terraform and OpenTofu compatibility, unit tests, formatting,
documentation, lint, and reachable dependency vulnerabilities. Live-platform
acceptance tests are separate and are not part of that CI gate.
