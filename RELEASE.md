# Release runbook

The Ferentin Terraform provider follows tag-driven releases. Pushing a
`vX.Y.Z` tag invokes [`.github/workflows/release.yml`](.github/workflows/release.yml),
which runs goreleaser, signs the checksum file with the org GPG key, and
creates a GitHub release that the Terraform registry ingests.

## One-time setup (registry publishing)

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

5. Replace the "published with the first signed release" placeholder in
   [`SECURITY.md`](SECURITY.md#verifying-a-release) with the key's fingerprint.

6. Cut the first release (below). Once its GitHub release is up, go to
   `Publish → Provider` on the registry and select this repo. The registry
   ingests the existing release and installs a webhook, so every later tag
   is picked up automatically.

## Cutting a release

1. Update [`CHANGELOG.md`](CHANGELOG.md): move `[Unreleased]` entries under a
   new `[X.Y.Z] - YYYY-MM-DD` heading.
2. Commit & push the changelog:

   ```sh
   git add CHANGELOG.md
   git commit -m "Release vX.Y.Z"
   git push origin main
   ```

3. Tag and push:

   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

4. Watch the **Release** workflow on GitHub Actions. When green, the GitHub
   release will appear at `https://github.com/ferentin-net/terraform-provider-ferentin/releases/tag/vX.Y.Z`
   and the Terraform registry will pick it up within a few minutes.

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
