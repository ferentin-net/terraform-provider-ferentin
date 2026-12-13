# Ferentin Provider v0.1.0

The first signed release candidate of the Ferentin provider for Terraform and
OpenTofu. It includes 25 resources and 22 data sources for managing a Ferentin
tenant.

## Included

- LLM and MCP providers, servers, access policies, routes, and usage limits.
- Policies for managed devices: AI-agent approvals, local MCP servers, tool
  call rules, destination rules, sandbox settings, and device groups.
- Data protection policies and Data Access Controls for supported MCP servers.
- Workload OAuth clients, identity providers, and keyless Google identities.
- OpenTelemetry sinks and routing policies.
- Resource import, catalog lookups, and working examples with scenario guides.

## Requirements

- Terraform 1.11.1 or later, or OpenTofu 1.11.1 or later.
- A Ferentin tenant and credentials with permission to manage the selected resources.
- Matching Ferentin platform features for the resources you use; Data Access
  Controls requires the tenant's Data Access Controls add-on.

Resource credential inputs use write-only attributes. Authentication supports
Ferentin CLI profiles, OAuth client credentials, and bearer tokens.

## Installation status

Registry registration is pending. The provider source address will be
`ferentin-net/ferentin` in both registries once indexed. Until then, use the
local installation instructions in DEVELOPMENT.md or the signed release
archives with a filesystem mirror.

## Verify downloads

The release includes platform ZIPs, a protocol 6 manifest, SHA-256 checksums,
a per-platform SPDX JSON dependency inventory, and a detached GPG signature
covering the archives, manifest, and inventories through the checksum list.
A Sigstore provenance bundle connects the release artifacts to their GitHub
Actions workflow and source commit. These provide verification evidence,
not a guarantee that software is free of malware.

Signing-key fingerprint: `98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2`.
The public key is in `keys/ferentin-provider-release.asc`. See SECURITY.md for
verification instructions and CHANGELOG.md for the full change history.

CI checks Terraform and OpenTofu compatibility, unit tests, formatting,
documentation, lint, and reachable dependency vulnerabilities. Live-platform
acceptance tests are separate and are not part of that CI gate.
