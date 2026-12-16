# Security Policy

## Reporting a Vulnerability

If you believe you have found a security vulnerability in the Ferentin
Terraform provider, please report it to us through coordinated disclosure.

**Do not report security vulnerabilities through public GitHub issues,
discussions, or pull requests.**

Email: security@ferentin.com

Please include as much of the following as you can:

- The type of issue (e.g. a secret written to state or logs, a credential sent
  to the wrong host, TLS verification skipped where it should not be)
- The resource, data source or provider argument affected
- A minimal configuration that reproduces it, with every secret removed
- Terraform version (`terraform version`) and provider version
- Proof-of-concept (if available)
- Impact assessment: what an attacker could achieve

We will acknowledge receipt within **2 business days** and aim to provide a
resolution timeline within **7 business days**.

Vulnerabilities in the Ferentin platform itself, rather than in this provider,
go to the same address.

## Supported Versions

| Version | Supported |
|---|---|
| Latest release | ✅ |
| All prior versions | ❌ |

The provider needs Terraform 1.11.1 or later, or OpenTofu 1.11.1 or later.
Their own security fixes land only in releases still maintained, so run one
of those.

## Disclosure Policy

- We will confirm the vulnerability and determine its impact.
- We aim to release a fix within **30 days** for critical issues, **90 days**
  for others.
- We will coordinate public disclosure with the reporter.
- We credit researchers in our release notes unless they prefer anonymity.

## Scope

**In scope:**
- The provider binary and every resource and data source it registers
- Provider authentication: shared `ferentin login` profiles, OAuth2
  client_credentials, and static tokens
- Handling of secrets in plan, state and logs
- TLS and redirect behaviour of the provider's connections

**Out of scope:**
- Denial-of-service attacks
- Social engineering of Ferentin staff
- Secrets a configuration places in an ordinary (not write-only) argument, or
  in Terraform state or plan files, which are protected by your state backend
- Issues in Terraform itself or in the OS keyring (report to their vendors)
- Theoretical vulnerabilities without proof of concept

## Verifying a Release

Every release publishes a `SHA256SUMS` file and a detached GPG signature over
it (`SHA256SUMS.sig`). The Terraform registry verifies that signature on
`terraform init`. To verify a download by hand:

```sh
gpg --import keys/ferentin-provider-release.asc
gpg --verify terraform-provider-ferentin_<version>_SHA256SUMS.sig \
             terraform-provider-ferentin_<version>_SHA256SUMS
shasum -a 256 -c terraform-provider-ferentin_<version>_SHA256SUMS --ignore-missing
```

Signing key fingerprint: **`98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2`**.
The [public signing key](keys/ferentin-provider-release.asc) is RSA 4096-bit,
created December 13, 2026, and expires December 12, 2028. Check this fingerprint
before trusting a release signature. The public key can be shared; its private
key and passphrase must remain secret.

## Security Practices

### What release verification establishes

A valid release signature authenticates the checksum list to the signing key;
matching checksums detect changes to the downloaded packages. These checks do
not establish that the code is free of malicious behavior or vulnerabilities.
CI tests intended behavior, and `govulncheck` checks for known vulnerabilities
that affect this module's build. Neither is a malware certification.

The release workflow generates an SPDX JSON software bill of materials
(SBOM) for each platform ZIP using a pinned Syft version. These inventories
are separate release assets; starting with v0.1.1, the Registry-compatible
GPG-signed checksum list covers only platform ZIPs and the manifest. Verify
the inventories using Sigstore provenance instead. GitHub Actions generates
Sigstore build-provenance attestations for the archives, inventories, manifest,
checksums, and detached signature. The release attaches the attestation bundle
as `v<version>.provenance.sigstore.json`.

Verify a downloaded ZIP against the expected repository, release workflow, and
tag (replace the version and platform with the package you downloaded):

```sh
gh attestation verify terraform-provider-ferentin_0.1.0_darwin_arm64.zip \
  --bundle v0.1.0.provenance.sigstore.json \
  --repo ferentin-net/terraform-provider-ferentin \
  --signer-workflow ferentin-net/terraform-provider-ferentin/.github/workflows/release.yml \
  --source-ref refs/tags/v0.1.0
```

For a stricter policy, also use `--source-digest` with the full source commit
SHA you have reviewed. Verify the `.zip.sbom.spdx.json` file with the same
command before relying on its contents. The bundle's own integrity is checked
by Sigstore verification; it is generated after the GPG checksum list and is
not included in that list.

Provenance establishes a connection to the source and build instructions;
an SBOM lists discovered components and versions. Neither certifies the
absence of malware or unknown vulnerabilities. Complete independent source
review and rebuilding also require access to all dependency sources; some
dependencies are private. A public provider repository alone does not provide
that access.

Provider plugins execute with the permissions of the user running Terraform
or OpenTofu. Verify packages before running them and use appropriately scoped
credentials for the environment being managed.

### Implementation safeguards

- **Secrets are write-only.** `ferentin_llm_provider`'s `api_key`,
  `credentials` and `external_id`, and `ferentin_workload_oauth_client`'s
  `client_secret` and `private_key_jwt_private_key` are write-only arguments:
  they are sent to the platform and never written to plan or state. Rotate one
  by bumping its `*_wo_version` companion. This needs Terraform or OpenTofu 1.11.1 or later.
- The provider's own `token` and `client_secret` are marked sensitive.
- **TLS is required.** `endpoint` and `auth_url` must be `https://`; `http://`
  is accepted only on `127.0.0.1`, `[::1]` or `localhost`. Certificate
  verification can be relaxed only for a named non-production destination, is
  never relaxed for a `*.ferentin.net` host, and is refused where a managed
  (MDM) configuration forbids it.
- Redirects that would carry a credential are followed only within one origin
  (or from port 80 to 443 on the same host).
- Shared-profile credentials are read from the OS keyring by the Ferentin CLI's
  SDK, under the same cross-process lock the CLI takes, so a concurrent
  `terraform apply` and `ferentin` command cannot corrupt a rotating refresh
  token.
- Error bodies from the platform are bounded and sanitised before they reach a
  diagnostic.
- GitHub Actions pinned to commit SHAs; `govulncheck` scans this module's own
  build on every push and pull request.
