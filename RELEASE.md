# Release runbook

The Ferentin Terraform provider follows tag-driven releases. Pushing a
`vX.Y.Z` tag invokes [`.github/workflows/release.yml`](.github/workflows/release.yml),
which runs goreleaser, signs the checksum file with the org GPG key, and
creates a signed **draft** GitHub release. Review its assets and release notes
before publishing it. Both registries ingest the published release after their
separate one-time registrations. Both use the same release assets and signing
key; no second build is needed.

## Current signing key

- Fingerprint: `98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2`.
- [ASCII-armored public key](keys/ferentin-provider-release.asc).
- RSA 4096-bit; expires December 12, 2028. Extend or rotate it before expiry,
  and register the updated public key with both registries.

The private key and passphrase are configured as GitHub Actions secrets. Their
names are `GPG_PRIVATE_KEY` and `PASSPHRASE`; never commit their values.

## One-time setup (registry publishing)

First configure the [GitHub App for private SDK access](DEVELOPMENT.md#github-actions-authentication).
All workflows need the repository variable `FERENTIN_CI_APP_CLIENT_ID` and secret
`FERENTIN_CI_APP_PRIVATE_KEY`. The App needs read-only Contents permission and
installation access to `ferentin-net/ferentin-cli-app` only. GitHub release
publishing uses the workflow's built-in `GITHUB_TOKEN` with `contents: write`.

1. Generate a GPG key for the provider. Choose **RSA and RSA, 4096 bits**
   (the registry does not accept ECC keys), and set a passphrase:

   ```sh
   gpg --full-generate-key
   gpg --armor --export-secret-keys <fingerprint> > private.asc
   gpg --armor --export <fingerprint> > public.asc
   ```

2. Add **repo secrets** at `Settings → Secrets and variables → Actions`:
   - `GPG_PRIVATE_KEY` — full contents of `private.asc`
   - `PASSPHRASE` — the GPG key passphrase

   Then delete `private.asc`, and keep the key itself in the team's secret store.

3. Sign in to [registry.terraform.io](https://registry.terraform.io) with
   GitHub and authorize the `ferentin-net` organization. If the org restricts
   OAuth apps, an org owner approves the Terraform Registry app under
   `Org settings → Third-party access`.

4. Upload the **public key** at `User Settings → Signing Keys`: choose the
   `ferentin-net` namespace and paste the contents of `public.asc`.

5. Record the key's fingerprint in
   [`SECURITY.md`](SECURITY.md#verifying-a-release) and add its public key under
   `keys/`. These are already recorded for the current key above.

6. Cut the first release (below). Once its GitHub release is up, go to
   `Publish → Provider` on the registry and select this repo. The registry
   ingests the existing release and installs a webhook, so every later tag
   is picked up automatically.

### OpenTofu registration

The provider repository must be public. Submit both of these forms using
GitHub's web UI (not `gh`, the API, or a direct metadata pull request):

1. [Submit new Provider](https://github.com/opentofu/registry/issues/new?template=provider.yml):
   enter `ferentin-net/terraform-provider-ferentin` as the **Provider Repository**.
2. [Submit new Provider Signing Key](https://github.com/opentofu/registry/issues/new?template=provider_key.yml):
   enter namespace `ferentin-net`, provider name `ferentin`, and paste the
   ASCII-armored **public** key from `public.asc`. Use the same key that signs
   the GitHub releases. The key must not be expired.
3. The signing-key submitter must have **public membership** in the
   `ferentin-net` GitHub organization. If that is not possible, contact the
   OpenTofu team through a separate issue for assistance.
4. Wait for the provider and key submissions to be approved. Once registered,
   OpenTofu indexes subsequent GitHub releases automatically; allow at least
   30 minutes before investigating a missing version. Search-page indexing
   may lag registry availability.

See the [OpenTofu submission instructions](https://github.com/opentofu/registry#adding-providers-modules-or-gpg-keys-to-the-opentofu-registry)
and [registry procedures](https://github.com/opentofu/registry/blob/main/PROCEDURES.md).
When rotating signing keys, register the new public key with **both** registries
before releasing with it.

### Compatibility gate

Before tagging, require green Terraform CI and both **OpenTofu compatibility**
jobs (latest 1.11 patch and latest stable). They validate acceptance fixtures
and all example configurations against the provider built from the checkout,
including write-only attributes, and check example formatting. They do not
apply resources or need platform credentials. Examples with external providers
also run init to install those dependencies; Ferentin is supplied locally.

Write-only attributes require [OpenTofu 1.11+](https://opentofu.org/docs/language/ephemerality/write-only-attributes/).
The shared examples require `>= 1.11.1`, so use OpenTofu 1.11.1 or newer when
checking them. With `tofu` installed locally, run the same validation gate:

```sh
tofu fmt -check -recursive -diff examples/
FERENTIN_TEST_CLI=tofu go test -v -count=1 -timeout 5m ./internal/provider \
  -run '^(TestAcceptanceFixturesValidate|TestExamplesValidate)$'
```

## Use with OpenTofu before registry publication

Use the signed GitHub package through a local filesystem mirror. This does not
require building the provider or access to its dependency sources. Install
OpenTofu 1.11.1 or later, GitHub CLI (`gh`), GnuPG (`gpg`), and `curl` first.

Downloading a draft requires a GitHub account with access to draft releases
in this repository. After publication, the same commands work before registry
indexing finishes.

### Download and verify

Start in a new working directory. The commands below target an Apple Silicon
Mac. For an Intel Mac use `darwin_amd64`; for a Linux x86-64 machine use
`linux_amd64`.

```sh
mkdir -p ferentin-tofu-local
cd ferentin-tofu-local

version=0.1.1
platform=darwin_arm64
archive="terraform-provider-ferentin_${version}_${platform}.zip"
mkdir -p .provider-downloads

gh release download "v${version}" \
  --repo ferentin-net/terraform-provider-ferentin \
  --pattern "$archive" \
  --pattern "terraform-provider-ferentin_${version}_SHA256SUMS" \
  --pattern "terraform-provider-ferentin_${version}_SHA256SUMS.sig" \
  --pattern "${archive}.sbom.spdx.json" \
  --pattern "v${version}.provenance.sigstore.json" \
  --dir .provider-downloads

curl -fsSL \
  "https://raw.githubusercontent.com/ferentin-net/terraform-provider-ferentin/v${version}/keys/ferentin-provider-release.asc" \
  -o .provider-downloads/public-key.asc

gpg --show-keys --with-fingerprint .provider-downloads/public-key.asc
```

Confirm the full fingerprint is
`98E5A633F3F82C6F3390F8AB2C63DB2AE02051E2` before importing it. Then verify the
signature and the downloaded ZIP's checksum:

```sh
gpg --import .provider-downloads/public-key.asc
gpg --verify \
  ".provider-downloads/terraform-provider-ferentin_${version}_SHA256SUMS.sig" \
  ".provider-downloads/terraform-provider-ferentin_${version}_SHA256SUMS"

(
  cd .provider-downloads
  shasum -a 256 -c --ignore-missing \
    "terraform-provider-ferentin_${version}_SHA256SUMS"
)
```

The ZIP must report `OK`. `--ignore-missing` skips the other platforms and
manifest, which were not downloaded. Starting with v0.1.1, SBOMs are excluded
from the Registry checksum list. Verify the provenance of both the ZIP and
its SBOM:

```sh
for payload in "$archive" "${archive}.sbom.spdx.json"; do
  gh attestation verify ".provider-downloads/$payload" \
    --bundle ".provider-downloads/v${version}.provenance.sigstore.json" \
    --repo ferentin-net/terraform-provider-ferentin \
    --signer-workflow ferentin-net/terraform-provider-ferentin/.github/workflows/release.yml \
    --source-ref "refs/tags/v${version}"
done
```

Inspect the SPDX JSON inventory to see the components Syft found in the
package. For a stricter verification policy, also pass `--source-digest` with
the full commit SHA you have reviewed. These checks establish release origin,
integrity, and build provenance; they are not a malware guarantee. See
[SECURITY.md](SECURITY.md#what-release-verification-establishes) for their limits.

### Configure a local provider mirror

Keep the ZIP packed in the mirror; do not rename or extract it:

```sh
mirror="$PWD/.provider-mirror"
mkdir -p "$mirror/registry.opentofu.org/ferentin-net/ferentin"
cp ".provider-downloads/$archive" \
  "$mirror/registry.opentofu.org/ferentin-net/ferentin/"

cat > local.tfrc <<EOF
provider_installation {
  filesystem_mirror {
    path    = "$mirror"
    include = ["registry.opentofu.org/ferentin-net/ferentin"]
  }
  direct {
    exclude = ["registry.opentofu.org/ferentin-net/ferentin"]
  }
}
EOF

export TF_CLI_CONFIG_FILE="$PWD/local.tfrc"
```

The shell fills in the current directory when writing `local.tfrc`; there is no
hardcoded user path. Keep `.provider-downloads/`, `.provider-mirror/`, and
`local.tfrc` out of version control. The direct-install exclusion prevents
OpenTofu from looking up Ferentin in the registry; other providers can still
use their registries.

Create `main.tf`:

```hcl
terraform {
  required_version = ">= 1.11.1"

  required_providers {
    ferentin = {
      source  = "ferentin-net/ferentin"
      version = "= 0.1.1"
    }
  }
}
```

Initialize and check the installed provider:

```sh
tofu init
tofu validate
tofu providers schema -json > provider-schema.json
```

`tofu init` can report `unauthenticated` for this local mirror: it has no
registry signing-key metadata. The manual GPG and checksum verification above
is therefore essential. Keep the generated `.terraform.lock.hcl` to pin the
installed package. Its locally computed hashes may cover only this platform.

To manage resources, add the authentication block and resources from the
[quick start](README.md#quick-start) or [examples](examples/). Use an appropriate
Ferentin tenant and credentials, run `tofu plan`, and review it before applying.
The schema check above needs no platform credentials and does not apply any
resources. Loading a provider for validation or planning executes its code.

Once the registry listing is available, run `unset TF_CLI_CONFIG_FILE` to return
to the default CLI configuration, then initialize from the registry. Remove the
local override from any persistent shell configuration as well, if you saved it.
See the [OpenTofu filesystem mirror documentation](https://opentofu.org/docs/cli/config/config-file/#explicit-installation-method-configuration)
for the mirror layout and installation rules.

## Cutting a release

1. Update [`CHANGELOG.md`](CHANGELOG.md): move `[Unreleased]` entries under a
   new `[X.Y.Z] - YYYY-MM-DD` heading. Update [`RELEASE_NOTES.md`](RELEASE_NOTES.md)
   with the version's highlights, requirements, and installation status; the
   workflow uses this file as the GitHub release description, filling in
   `@@SOURCE_SHA@@` and `@@RELEASE_RUN_URL@@` with the exact build's source
   commit and workflow URL.
2. Commit & push the release preparation, then require green CI for that commit:

   ```sh
   git add CHANGELOG.md RELEASE_NOTES.md
   git commit -m "Release vX.Y.Z"
   git push origin main
   ```

3. Tag and push:

   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. Watch the **Release** workflow on GitHub Actions. When green, open the
   **draft** in the repository's GitHub Releases page. Confirm the notes and
   download its platform ZIPs, per-platform `.zip.sbom.spdx.json` inventories,
   manifest, `SHA256SUMS`, `SHA256SUMS.sig`, and provenance bundle. Check that
   only the manifest and each ZIP appear in the Registry checksum list;
   verify all checksums and the GPG signature against the fingerprint above.
   Verify provenance against this repository, the release workflow, the tag,
   and the exact reviewed source commit. The Release workflow must be green
   through attestation verification and provenance-bundle upload.
   The draft is not indexed by either registry.

5. Publish the reviewed draft. The Terraform registry then picks it up once
   registered; OpenTofu indexes the same release after its registration has
   been approved. Update the README's availability statement only after
   checking the live registry listings.

6. Verify the published version in **separate clean directories** for Terraform
   and OpenTofu, without local `dev_overrides`. Create this `main.tf` in each
   directory, replacing `X.Y.Z` with the exact released version:

   ```hcl
   terraform {
     required_providers {
       ferentin = {
         source  = "ferentin-net/ferentin"
         version = "= X.Y.Z"
       }
     }
   }
   ```

   Run `terraform init -backend=false` in one directory and
   `tofu init -backend=false` in the other. Both should install the exact
   version and report its signing key. The short source address resolves to
   each CLI's own default registry. This check needs no platform credentials
   and makes no API changes.

Never replace assets for an already-published version. Correct mistakes by
publishing a new version so existing checksums and lock files remain valid.

## Versioning

SemVer per [CHANGELOG.md](CHANGELOG.md):

- **Patch (`X.Y.Z+1`)** — bug fixes, doc updates, no schema changes.
- **Minor (`X.Y+1.0`)** — additive schema changes (new attributes, new
  resources, new validators that previously-valid configs still satisfy).
- **Major (`X+1.0.0`)** — breaking changes: removed/renamed attributes,
  stricter validators that reject previously-accepted values, state-shape
  changes that require migration.

The provider is `0.x` until it covers the full v1 entity surface in the
design doc and has shipped at least one major-customer install.
