# Local development

## Prerequisites

- Go 1.26+ (Go 1.24+ for the `tool` directive in `go.mod`)
- Terraform 1.11.1+ for any `terraform` commands. 1.11.1 is the provider's floor: every
  secret it accepts is a write-only argument, which Terraform before 1.11 cannot set, and
  1.11.0 cannot plan one set from a variable that is both `ephemeral` and `sensitive`
  ([hashicorp/terraform#36603](https://github.com/hashicorp/terraform/issues/36603)).
- A local checkout of [`ferentin-cli-app`](https://github.com/ferentin-net/ferentin-cli-app) **alongside** this repo (`../ferentin-cli-app/`). The SDK is not published as a standalone module; see [Module path quirks](#module-path-quirks) for the `go.work` setup that wires the two together.
- `GOPRIVATE` configured for the org, once per machine:

  ```sh
  go env -w GOPRIVATE='github.com/ferentin-net/*'
  ```

  Without it Go tries to verify the private SDK module against `sum.golang.org` and fails with a 404 — **even in workspace mode**, where it never needs to download the module at all. CI sets the same value (see the `GOPRIVATE` env block in `.github/workflows/ci.yml`).

## GitHub Actions authentication

CI, release, and manual acceptance workflows download the private
`ferentin-net/ferentin-cli-app` module using a GitHub App installation token.
Every job creates its own token, restricted to that repository with
**Contents: read**. The token expires after one hour and the token action
revokes it at job completion. Local development continues to use your own Git
access or the sibling checkout; it does not need the App private key.

An organization owner or GitHub App manager must configure the following:

1. Open `ferentin-net → Settings → Developer settings → GitHub Apps → New GitHub App`.
   Choose an available name such as `Ferentin CI SDK Reader` and use
   `https://github.com/ferentin-net` as the homepage URL.
2. Disable **Webhook → Active**. Leave callback/setup URLs empty and user
   authorization and device flow disabled; this App only authenticates CI.
3. Under **Repository permissions**, grant **Contents: Read-only**.
   GitHub includes read-only Metadata automatically. Leave other repository,
   organization, and account permissions at **No access**.
4. Under **Where can this GitHub App be installed?**, choose **Only on this account**.
   Create the App, then select **Install App**, install on `ferentin-net`, and
   choose **Only select repositories → ferentin-cli-app**. The provider
   repository does not need to be selected for the App installation.
5. Copy the App's **Client ID** (not its client secret or numeric App ID).
   Under **Private keys**, generate a private key and keep the downloaded PEM
   file in the team's secret store.
6. In `terraform-provider-ferentin → Settings → Secrets and variables → Actions`,
   configure these **repository-level** entries so all three workflows can
   use them:

   | Type | Name | Value |
   | --- | --- | --- |
   | Variable | `FERENTIN_CI_APP_CLIENT_ID` | App Client ID |
   | Secret | `FERENTIN_CI_APP_PRIVATE_KEY` | Entire PEM private key, including header/footer and newlines |

7. If the organization restricts allowed Actions, allow
   `actions/create-github-app-token` along with the existing workflow actions.
   Run CI on a trusted branch and confirm the private SDK downloads. After a
   successful migration, delete the old `FERENTIN_CI_PAT` Actions secret and
   revoke the underlying PAT if it has no other consumers.

The App private key is separate from the GPG release-signing key. Release
publishing still uses this provider repository's built-in `GITHUB_TOKEN`;
the App has no write access. The Git URL rewrite only targets the private SDK.

Fork pull requests and Dependabot-triggered runs do not normally receive the
App private-key secret, so jobs requiring the SDK cannot authenticate there.
Do not switch to `pull_request_target` to run untrusted contributions with this
key; review changes before running them on a trusted branch.

See [GitHub App registration](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/registering-a-github-app)
and the [installation-token action](https://github.com/actions/create-github-app-token).

## Build & install for local Terraform

```sh
make install
```

That builds the binary and drops it at:

```
~/.terraform.d/plugins/registry.terraform.io/ferentin-net/ferentin/dev/<os_arch>/terraform-provider-ferentin
```

Add this to `~/.terraformrc` so `terraform` finds the dev build instead of the registry:

```hcl
provider_installation {
  dev_overrides {
    "ferentin-net/ferentin" = "/Users/<you>/.terraform.d/plugins/registry.terraform.io/ferentin-net/ferentin/dev/<os_arch>"
  }
  direct {}
}
```

Now `terraform init` skips registry resolution for this provider, and every `make install` is a hot-reload.

## Run an example

```sh
cd examples/resources/ferentin_edge_site
terraform init     # no-op with dev_overrides
terraform plan -var "tenant_id=$FERENTIN_TENANT_ID" -var "ferentin_token=$FERENTIN_TOKEN"
```

The provider expects `endpoint`, `tenant_id`, and `token` either on the block or via `FERENTIN_*` env vars.

## Acceptance tests

```sh
make testacc
```

Acceptance tests need real platform endpoints; set:

```sh
export TF_ACC=1
export FERENTIN_ENDPOINT=https://api.local.ferentin.test
export FERENTIN_TENANT_ID=...
export FERENTIN_TOKEN=$(... mint via curl, see ferentin-cli-app/CLAUDE.md ...)
```

Local dev's certificate is signed by the local CA; trust that CA rather than
skipping verification (see "Running acceptance tests" below).

For the moment, only smoke acceptance is wired (Phase 2 MVP); full coverage follows in subsequent batches per §5 of the design doc.

## Provider runtime debugging

Run with `--debug`:

```sh
./terraform-provider-ferentin --debug
# Copy the printed TF_REATTACH_PROVIDERS env var and use:
TF_REATTACH_PROVIDERS='...' terraform apply
```

Attach delve to the running process by PID.

## Running acceptance tests

The acceptance suite (`TestAcc*`, gated by `TF_ACC=1`) creates and destroys real
resources against a live platform. **Run it against local dev, never production.**

```sh
feri a                                    # admin-api-server on the nginx profile
export FERENTIN_TENANT_ID=<tenant-uuid>
export FERENTIN_CLIENT_ID=<cc-client>     # or export FERENTIN_TOKEN=<jwt>
export FERENTIN_CLIENT_SECRET=<secret>
make testacc-local
```

`testacc-local` defaults `FERENTIN_ENDPOINT` to `https://api.local.ferentin.test`
and verifies TLS. Local dev's certificate is signed by the local CA, so a machine
that trusts that CA needs nothing more. Check with

```sh
/usr/bin/curl -sS -o /dev/null -w '%{http_code}\n' https://api.local.ferentin.test/
```

Any HTTP status (a `404` or `401` is fine) means the certificate is trusted; a
certificate error means it is not. On macOS use `/usr/bin/curl`: Go checks
certificates against the system keychain, as Apple's curl does, while a
Homebrew curl may use its own CA bundle and disagree. On Linux, Go reads
`SSL_CERT_FILE` / `SSL_CERT_DIR`; pointing those at the local CA is a better fix
than skipping verification.

The target fails fast if admin-api is unreachable, and warns if curl does not
trust its certificate.

`FERENTIN_INSECURE_SKIP_VERIFY` is not set for you. On a machine whose managed
(MDM) configuration forbids skipping verification the provider refuses it, and
every test fails with "Certificate verification cannot be skipped on this
machine". Export `FERENTIN_INSECURE_SKIP_VERIFY=1` yourself only on a machine
that does not trust the local CA and allows skipping.

### Scopes the test principal needs

A missing scope shows up as a bare `403` on one test while everything else
passes, which reads like a code bug and is not one. Each row is the `:rw` scope
the resource's controller requires; the matching `:r` (or `:admin`) covers the
read-only data sources.

| Resource(s) | Scope | Controller |
| --- | --- | --- |
| `ferentin_edge_site` | `edge:rw` | `EdgeSiteController` |
| `ferentin_llm_provider` | `provider:rw` | `ProviderInstanceController` |
| `ferentin_mcp_provider`, `ferentin_mcp_server`, `ferentin_mcp_server_from_card` | `mcp:servers:rw` | `McpTenantProviderController`, `McpProviderInstanceAdminController` |
| `ferentin_llm_policy`, `ferentin_endpoint_destination_rule`, `ferentin_endpoint_mcp_rule`, `ferentin_endpoint_policy_settings`, `ferentin_endpoint_sandbox` | `policy:rw` | `LlmPolicyController`, `EndpointPolicyController`, `EndpointMcpRuleController` |
| `ferentin_mcp_policy` | `policy:rw` or `mcp:policies:rw`; `policy:rw` once it names `targets` | `McpPolicyController` |
| `ferentin_mcp_route`, `ferentin_mcp_scope_defaults` | `policy:rw` | `McpRouteController`, `McpScopeDefaultsController` |
| `ferentin_data_protection_policy` | `policy:rw` (+ `policy:t` to test) | `DataProtectionPolicyController` |
| `ferentin_usage_policy` | `policy:rw`, and the `token_quota_policy` feature on the tenant (403 otherwise) | `TokenQuotaPolicyController` |
| `ferentin_otel_sink`, `ferentin_otel_policy` | `otel:rw` | `OtelSinkController`, `OtelPolicyController` |
| `ferentin_ai_agent` | `clients:agent:rw` | `AdminOidcClientController` |
| `ferentin_workload_oauth_client`, `ferentin_workload_identity_provider` | `idps:rw` | `WorkloadOAuthClientController`, `WorkloadIdentityProviderController` |
| `ferentin_device_group` | `devices:groups:rw` *or* `devices:rw` | `DeviceGroupController` |

`hasWriteAccess('x')` accepts `x:rw` or `x:admin`; `hasReadAccess('x')` also
accepts `x:r`. There is no global `admin` scope that covers all of these — the
workload tests need `idps:rw` specifically, not a blanket grant.

The seeded `ferentin.iac.operator` role carries the policy and device scopes. A
role-bound `client_credentials` client on a platform older than migration 1215
has no `devices:groups:rw` and will 403 on the device-group tests.

**`idps:rw` is a deliberate exclusion, not a gap.** Platform migration 783 keeps
identity scopes (`idps:rw`, `users:rw`, `scim:rw`) out of `ferentin.iac.operator`
— it calls them "the highest blast-radius IaC mistake" — along with
`policy:activate` (separation of duties) and the self-escalation denylist
(`clients:rw`, `keys:rw`, …). Do **not** widen that role to turn the workload
tests green; that dissolves a boundary the platform team drew on purpose. Those
two tests skip themselves when the platform answers 403 — keyed off the API's
own answer, not the token's `scope` claim, since `hasScopeInTenant` consults the
role binding for the tenant and a token can carry a scope the principal cannot
exercise there. To run them for real, opt in:

```sh
FERENTIN_ACC_IDENTITY_SCOPES=1 make testacc-local RUN='TestAccWorkload'
```

Run them as a principal that legitimately carries `idps:rw` — a tenant admin, or
a purpose-built role — rather than by editing the IaC one.

`TestAccManagedSkill_basic` skips the same way, and runs with the same variable:
the IaC roles hold no `skills:*` scope. It needs `skills:r`, `skills:rw`,
`skills:distribute` and `devices:groups:rw`.

### Usage policy unit limits

`TestAccUsagePolicy_unitLimits` needs an MCP server connection whose card declares a metering pool,
which a tenant does not have by default. It skips unless both are set:

```sh
FERENTIN_ACC_METERED_SERVER_ID=<connection uuid> FERENTIN_ACC_METERED_POOL=credits \
  make testacc-local RUN='TestAccUsagePolicy'
```

### Running a subset

Each test, and each step within one, builds a fresh provider — so under
`FERENTIN_CLIENT_ID` auth each mints its own token, and a full suite trips the
auth server's `client_credentials` burst limit (10 per 10s). Scope the run:

```sh
make testacc-local RUN='TestAccDeviceGroup|TestAccEndpointDestinationRule'
```

`FERENTIN_TOKEN` avoids minting entirely and is the better choice for a full
run.

### Test rows are not cleaned up

A run killed part-way (rate limit, `^C`, a panic) leaves whatever it created
behind, and nothing sweeps it. Fixture names carry a per-process random tag so a
re-run does not collide with those leftovers — see `randomSuffix`. Rows named
`tf-acc-*` in local dev are safe to delete by hand.

**Why not CI.** The platform has exactly two environments — `nginx` (local dev)
and `aws-secure` (production). A GitHub-hosted runner cannot reach local dev, and
`.github/workflows/acceptance.yml` hard-blocks production. It is not a policy
preference: `TestAccEndpointPolicySettings_tenantDefault` upserts the
tenant-default endpoint posture, which on production changes what every managed
device in the tenant enforces, and destroy of that row is deliberately a no-op —
so an interrupted run leaves production posture at whatever the test last set,
with no cleanup path. The workflow is retained for the day a staging environment
exists.

## Module path quirks

The cli-app SDK module is `github.com/ferentin-net/ferentin-cli-app/pkg/adminapi`.

### Use `go.work`, never a committed `replace`

To develop against your local SDK checkout, create a Go workspace **inside this repo**:

```sh
go work init . ../ferentin-cli-app
go work edit -godebug=x509sslcertoverrideplatform=0
```

The second line is not optional. In workspace mode Go reads `godebug` from
`go.work` and ignores the one in `go.mod`, so without it a local build lets
`SSL_CERT_FILE` replace the macOS and Windows certificate store, which release
builds (built from `go.mod`, no workspace) do not.
`TestDefaultGODEBUG_KeepsPlatformTrust` (every OS) and
`TestSSLCertFile_DoesNotReplacePlatformTrust` (macOS and Windows) fail if it
is missing.

`go.work` and `go.work.sum` are gitignored. Nothing else changes — `go build`, `go test`, and `make install` all pick up the sibling checkout automatically. `GOWORK=off` restores proxy resolution if you need to reproduce a CI failure locally.

**Do not add `replace github.com/ferentin-net/ferentin-cli-app => ../ferentin-cli-app` to `go.mod`.** A committed `replace`:

- breaks CI, where `../ferentin-cli-app` does not exist in the checkout;
- breaks the registry build the same way, and that failure only surfaces at publish time;
- is easy to forget, because it makes local builds pass.

The `no-replace` job in `.github/workflows/ci.yml` fails the build if one is present, and also fails if `go.work` is ever committed.

### Landing a change that spans both repos

When a provider change consumes SDK code that doesn't exist upstream yet, the provider branch **cannot** go green until the SDK side lands. That is the intended signal, not something to route around. The merge train:

1. Merge the `ferentin-cli-app` PR.
2. Here: `go get github.com/ferentin-net/ferentin-cli-app@<merge-sha>`. This produces a pseudo-version (e.g. `v0.4.6-0.20260616165901-4f510243e4fe`) — **no tag is required**, which is how the current requirement was pinned.
3. Commit the `go.mod` / `go.sum` change and push. CI now resolves the real module and goes green.
4. Merge the provider PR.
