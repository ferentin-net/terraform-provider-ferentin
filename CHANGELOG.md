# Changelog

All notable changes to the Ferentin Terraform provider are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
the provider adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **`restrict_web_fetch` and `restrict_web_search` on `ferentin_endpoint_sandbox`**:
  hold Claude Code's own web fetch and web search tools, which run outside the
  sandbox, to the same domains as sandboxed commands. Unset keeps what the
  platform has, so existing configurations plan no change. They are saved
  whatever agents the devices run: a device whose agent does not support them
  stays unrestricted.

### Changed
- **`hook_rule_enforcement = "enforce"` and `browser_destination_recording = "on"`
  no longer wait for the whole fleet**
  (ferentin-net/ferentin-platform#3011, ferentin-net/ferentin-platform#3830): the
  platform saves both whatever agent builds the devices run, so the provider no
  longer reports a conflict on them as fleet readiness. A device whose agent
  cannot deny (before 1.2.74) lets the call run and stops taking policy updates
  until the agent is updated. One whose agent cannot record records nothing.
  `credential_protection = "report_only"` still needs every active
  device in the scope to read it.

## [0.3.0] - 2026-12-29

### Added
- **`alert_config` on `ferentin_usage_policy`**
  (ferentin-net/ferentin-platform#3959): `enabled` and `thresholds` set when
  administrators hear that a daily token or dollar budget for model calls is
  filling up. Anything left out keeps what the policy has, so existing
  configurations plan no change. Slack channels and email addresses stay in the
  console, and an update keeps them. A plan warns when alerts are on for a
  policy that raises none: one with no daily model budget, or for edge sites
  only.
- **`ferentin_alert_settings`** (ferentin-net/ferentin-platform#3959): which
  alerts administrators get, how soon and in which Slack channels and email
  addresses. Only what the configuration sets is managed, down to a single
  alert. `channels` and `tell_administrators` need a tenant administrator, so a
  service account can manage `deliveries` and `source_channels` alone. Needs the
  Business plan or above. Destroy leaves the settings in force, with a warning.
- **`ferentin_slack_workspace` and `ferentin_slack_workspaces`**: look up the
  connected Slack workspaces, whose `id` the alert channels take. Need
  `clients:r`.

## [0.2.0] - 2026-12-27

### Added
- **Examples for the new endpoint AI catalog entries**: block hosted LLM routers
  such as OpenRouter, which pass every rule that names a vendor's hosts, and
  block personal Antigravity plans. The approved AI guide and example gain a
  router rule. A platform without these catalog entries refuses the rules.
- **`agent_flow_recording` on `ferentin_endpoint_policy_settings`**
  (ferentin-net/ferentin-platform#3840): `off` stops recording the connections
  of the AI agents a scope allows. `on` is the default. Recording allows and
  blocks nothing, and starts with the Ferentin Endpoint release that supports
  it. Sent only when configured, and never refused over the devices' agent
  builds. `ferentin_endpoint_policy_settings_scopes` reports it.
- **`mcp_server_destination_recording` on `ferentin_endpoint_policy_settings`**
  (ferentin-net/ferentin-endpoint#2228): `off` stops recording the hosts that
  local MCP servers connect to on people's devices. `on` is the default. Sent
  only when configured, and never refused over the devices' agent builds.
  `ferentin_endpoint_policy_settings_scopes` reports it.
- **`browser_destination_recording` on `ferentin_endpoint_policy_settings`**
  (ferentin-net/ferentin-platform#3830): `on` records which sites AI agents ask
  to open in a browser on people's devices, host only. `off` is the default.
  Sent only when configured. The platform refuses turning it on with 409 until
  every active device in the scope reads the setting, and that refusal is
  reported as fleet readiness rather than a name clash.
  `ferentin_endpoint_policy_settings_scopes` reports it.
- **Managed skills** (ferentin-net/ferentin-platform#3741): `ferentin_managed_skill`
  uploads a skill folder and plans a new version when a file in it changes,
  `ferentin_managed_skill_assignment` sends it to device groups, and
  `ferentin_managed_skills_settings` turns on the approved-skills-only lock.
  `ferentin_managed_skills` and `ferentin_managed_skill_versions` list what
  exists. A version still needs a person's approval in the admin console. The
  provider's client needs `skills:r`, `skills:rw` and `skills:distribute`, which
  the built-in `ferentin.iac.*` roles do not hold; the guide shows how to add
  them to a service account. New guide and example:
  Distribute agent skills to managed devices.
- **Network and sandbox limits for local MCP servers**
  (ferentin-net/ferentin-platform#3685, ferentin-net/ferentin-platform#3631):
  `ferentin_mcp_local_server_network` and
  `ferentin_mcp_local_server_containment`. Destroying either goes back to what
  the server inherits.
- **Keyless Vertex AI** (ferentin-net/ferentin-platform#3619):
  `gcp_workload_identity_id`, `google_project_id` and `google_location` on
  `ferentin_llm_provider`, and `allowed_llm_provider_types` on
  `ferentin_gcp_workload_identity`, whose `allowed_provider_ids` may now be
  empty. A privileged identity change now also names the LLM providers it pauses.

### Fixed
- **Creating `ferentin_endpoint_agent_approval` or `ferentin_endpoint_sandbox` no
  longer overwrites one saved during the apply** (#64): both already refused one
  that existed when the create started, but replaced one saved in the console a
  moment later. That create now fails, leaves the saved one unchanged and says to
  import it. Needs a platform with ferentin-net/ferentin-platform#3869; an older
  one behaves as before.
- **Endpoint rules in the docs named catalog slugs that do not exist.** The
  `ferentin_endpoint_destination_rule` docs and the `complete` and
  `endpoint-fleet` examples used `catalog_slug = "openai"` and `"anthropic"`,
  which are LLM provider slugs. The platform accepts them, but the endpoint AI
  catalog has neither, so the rule matches nothing and a `block` blocks nothing.
  **Check your own rules:** use `chatgpt` or `codex-cli`, and `claude-ai` or
  `claude-code`. The ChatGPT examples also named only `com.openai.chat`, which
  misses the app downloaded from OpenAI (`com.openai.codex`). Documentation and
  examples only.
- **What data protection scans on Codex** (ferentin-net/ferentin-platform#3839):
  the guide and `tool_input_unscanned_action` say that MCP call arguments are
  scanned on Codex in agent releases later than 1.6.78, and that the setting has
  covered shell commands since agent 1.5.2. Documentation only.
- `ferentin_llm_provider`: changing `model_constraints` erased every other
  stored provider option, such as a Bedrock role ARN or a Vertex project.
  Removing `model_constraints` now removes it instead of failing the apply. An
  imported provider no longer plans a replacement. A `model_constraints` removed
  outside Terraform now shows as drift. The documented `auth_type`
  values are now the ones that work, and `service_account_key` on a Vertex AI
  provider fails the plan, because the platform never stored the key.
- Deleting an identity that is still in use says what uses it, instead of
  suggesting that its name is taken.

### Platform changes
These change what an existing configuration does. The provider behaves as before.
- `ferentin_edge_site`: `verify_upstream_tls = false` and
  `allow_http_upstream = true` no longer cover `public` MCP servers
  (ferentin-net/ferentin-platform#3828). An internal server registered as
  `public` with a private certificate or an `http://` URL stops working when the
  edge upgrades. Make it `edge_routed`.
- `ferentin_llm_provider`: with `model_constraints` set to `mode = "all"` or
  `"blocklist"`, the cloud gateway now serves the models. It used to answer 403
  for every one (ferentin-net/ferentin-platform#3823).
- Policy criteria: a condition on `email` ignores case, whatever
  `case_sensitive` says (ferentin-net/ferentin-platform#3800). On managed
  devices this starts with endpoint agent 1.6.78.
- `ferentin_endpoint_destination_rule`: a rule on `antigravity` or
  `antigravity-ide` without `catalog_roles` matched nothing. It now matches the
  hosts Google documents for them, with no activation. One on `antigravity-cli`
  covers more hosts (ferentin-net/ferentin-platform#3840).
- `ferentin_endpoint_agent_approval`: a `block` on `chatgpt` now also stops the
  app from starting, from endpoint agent 1.6.76
  (ferentin-net/ferentin-platform#3833).

## [0.1.1] - 2026-12-16

### Fixed
- Restrict the Registry's signed checksum list to provider ZIPs and the manifest.
  Including SBOM entries caused v0.1.0 ingestion to fail with "missing files in
  request body". Per-platform SPDX inventories remain separate release assets
  covered by Sigstore provenance. Update release verification to enforce the
  Registry-compatible layout.

## [0.1.0] - 2026-12-13

First signed release candidate for `ferentin-net/ferentin`, with 25 resources
and 22 data sources. Registry registration is pending.

### Added
- **Release verification evidence:** per-platform SPDX JSON dependency inventories
  are included in the signed checksums. Sigstore build-provenance attestations
  bind the release artifacts to their source commit and release workflow.
- **Named callers on `ferentin_mcp_server`** (ferentin-net/ferentin-platform#3600):
  `named_callers_required` admits only named service accounts to a server
  whose upstream credential is shared by every caller (`google_wif`,
  `cc_federated`, `static_bearer`, `custom_headers`). On by default for
  `google_wif`, off otherwise; refused on a per-user strategy and on an
  edge-routed server. `callers` (renamed from `google_wif_callers`, which no
  release carried) names them at create, where the platform writes the
  server's own allow policy; it is read at create only, so a later change,
  or callers added to a server that does not already have the setting on,
  is refused at plan with the policy to edit instead. An update sends the
  setting only when it changes, since turning it off needs `policy:rw`.
  Left unset, it is planned true for `google_wif` and whenever `callers` is
  set, so a server turned off outside Terraform shows a diff. Moving a
  restricted server to a per-user strategy or to edge routing needs an
  explicit `named_callers_required = false`. Turning it on needs every
  granting policy to name its callers first, so apply the policy change
  before the server's.
  Needs a platform with ferentin-platform a0215aec7. `ferentin_mcp_server_from_card`
  does not take the setting: a card import has no callers.
- **Keyless Google access for Google-hosted MCP servers**
  (ferentin-net/ferentin-platform#3589). Needs a platform with keyless Google
  identities enabled, and a catalog entry that offers them.
  - **`ferentin_gcp_workload_identity`**: a Google identity that Ferentin mints
    tokens through by Workload Identity Federation, with no Google key. Its
    `setup` attribute holds what the workload identity pool provider and the
    IAM binding must name. A privileged change is refused at plan, listing
    the servers and callers it pauses, until `confirm_privileged_change` is
    set. Every update sends If-Match.
  - **`ferentin_mcp_server`**: `upstream_auth_strategy = "google_wif"`, with
    `gcp_workload_identity_id`, `callers` (see named callers below) and the
    computed `google_wif_test_required`. Moving an existing server onto
    `google_wif` replaces it.
  - **`data.ferentin_gcp_workload_identity_test`** and
    **`data.ferentin_mcp_server_google_wif_test`** run the token chain and
    name the failing step; a pass resumes paused servers.
  - The `google-drive-keyless` example and guide: Google Drive from the
    catalog, read as one Workspace robot user, Google Cloud side included.
- **`ferentin_usage_policy`**: limits on tokens, dollars and one MCP server's
  units, per minute, day or month (ferentin-net/ferentin-platform#3497,
  #3501), the platform's usage policies (formerly token quota policies). Sets
  scope, criteria, the action on a limit (`ENFORCE` or `MONITOR`), which
  spend dollar limits count (`cost_traffic`), the monthly reset day and the
  edges a policy applies at. Budget alerts are left to the console: an apply
  never changes them. Removing a block from the config clears it on the
  policy. Clearing token limits or criteria needs a platform with
  ferentin-platform 7e0d4a1aa and 6aa4eb85a; an older platform keeps them and
  the apply reports an inconsistent result.

- **Data Access Controls on `ferentin_mcp_policy`** (ferentin-net/ferentin-platform#3559):
  `resource_scopes` narrows a policy's Google Drive, Slack, Salesforce,
  Notion, OneDrive and Box servers to the folders, channels, records and
  pages its rules name, and `stored_resource_scopes` shows the platform's
  canonical form. Adding or changing rules needs the tenant's Data Access
  Controls add-on (tenant feature `data_access_controls`, ferentin-platform
  02d281418). Without it the apply fails on `resource_scopes`, explains the
  add-on and says that removing the rules is still accepted. See the
  `data-access-controls` guide and example.

### Changed
- **Dependency refresh:** updated the pinned API SDK and 14 other dependency
  modules, including Go networking, cryptography, and gRPC libraries.
- **Terraform 1.11.1 is the documented minimum.** Terraform 1.11.0 cannot plan
  a write-only argument set from a variable declared both `ephemeral = true`
  and `sensitive = true`, the natural way to pass `api_key`, `credentials`,
  `client_secret` or `private_key_jwt_private_key`
  ([hashicorp/terraform#36603](https://github.com/hashicorp/terraform/issues/36603),
  fixed in 1.11.1). The examples and guides now declare
  `required_version = ">= 1.11.1"`, so a copied config names the version
  instead of failing at plan. The provider itself still loads on 1.11.0. A
  release HashiCorp still maintains (1.16 or 1.17 today) is recommended: 1.11
  stopped receiving fixes in August 2025.
- **OpenTofu 1.11.1 or later is supported.** OpenTofu added write-only
  attributes in 1.11, and the examples' `required_version = ">= 1.11.1"`
  applies to OpenTofu's own version. CI validates the examples and acceptance
  fixtures with OpenTofu's last 1.11 patch and its latest release. The
  provider is not yet listed in the OpenTofu registry; see
  [RELEASE.md](RELEASE.md) for registration.

### Pre-release development

The entries below record what changed while the provider was in development.
The breaking changes apply only to configs written against pre-release builds.

### BREAKING CHANGES
- **One MCP policy for remote and local MCP servers.** The platform's MCP
  policy now governs local servers started on managed devices as well as
  remote ones reached through the gateway (ferentin-net/ferentin-platform#3256,
  ADR 0029), and the provider follows it. No compatibility shims: configs
  that used the old shapes fail at plan and need the edits below.
  - **`ferentin_endpoint_mcp_rule` authors call-time tool rules only.**
    `match_kind` takes `tool_name`, `command_binary` or `tool_behavior`, and
    `action` and `steer_to_url` are gone (every rule is a block). These are
    the rules the unified model cannot express; the platform keeps them as
    endpoint MCP rules. Server rules move:

    | Was (`ferentin_endpoint_mcp_rule`) | Now |
    | --- | --- |
    | `block` on `host` / `url_prefix` / `package` / `argv_contains` | `ferentin_mcp_policy` with `effect.type = "deny"` and `targets` |
    | `allow` on `host` / `url_prefix` / `package` | `ferentin_mcp_policy` with `effect.type = "allow"` and `targets` (`applies_at` defaults to `admit`) |
    | `steer` | `ferentin_mcp_route` |
    | `app_bundle_ids` | an `app_bundle_id` target |

    Write the replacement, then remove the old resource from config so the
    apply deletes the rule. Refreshing a server rule in state warns and names
    the replacement rather than failing, so the old resource can still be
    destroyed. The platform has since retired server rules outright
    (ferentin-net/ferentin-platform#3344): it refuses a server kind with
    `mcp_rule_kind_retired`, removed `convert-endpoint-rules`, and deleted any
    server rule left, so one still in state drops out on the next refresh.
    Terraform users convert in HCL.
  - **`ferentin_endpoint_policy_settings` loses `unapproved_mcp_action`,
    `local_mcp_risk_policy` and `local_mcp_approval_config`.** They are
    `server_approval`, `tool_vetting_risk_policy` and
    `tool_vetting_approval_config` on the new `ferentin_mcp_scope_defaults`,
    which writes the same posture row. Move the values there; removing them
    from the settings resource leaves the stored values in place, so nothing
    changes on devices in between. `ferentin_endpoint_policy_settings_scopes`
    no longer reports `unapproved_mcp_action`.
  - **`ferentin_mcp_policy`'s `description` and `provider_instances` are no
    longer Computed**, and every update restates `criteria`, `targets`,
    `unless` and `description`. Removing one from config now clears it on
    the platform; earlier versions left the stored value in place. Read the
    first plan after upgrading. `priority` defaults to `100` and must be
    1-1000.

- **Plain `http://` endpoints are refused.** A profile or managed `endpoint`,
  the provider's `endpoint`, and a client_credentials `auth_url` must use
  `https://`; `http://` is accepted only on `127.0.0.1`, `[::1]` or
  `localhost`. An admin token sent over http can be read and replayed by
  anyone on the network path. The refusal names the attribute (or, for a
  profile, says where the endpoint is set). From ferentin-cli-app #211/#214
  (ferentin-net/ferentin-cli-app#183).

- **Terraform 1.11 is the minimum supported version.** Every secret the
  provider accepts is a write-only argument, and Terraform added those in
  1.11: `ferentin_llm_provider`'s `api_key`, `credentials` and `external_id`,
  and `ferentin_workload_oauth_client`'s `client_secret` and
  `private_key_jwt_private_key`. Earlier versions cannot set them. The
  examples now declare `required_version = ">= 1.11"`, and CI runs the unit
  tests and fixture validation on 1.11 and on the latest release.

- **A data protection policy's `effects` must name detectors the policy
  enables.** An effect applies only to detectors its own policy enables
  (`enabled_profiles` plus `enabled_detectors`, minus `disabled_detectors`),
  so an entry like `US_SSN = "block"` on a policy whose only profile is
  `SECRETS` was saved, shown in the plan, and enforced nothing. The platform
  now refuses it with a `400` naming the detector, on any provider version, so
  a config that applied before can fail at `terraform apply`. An update is
  judged on the result when it changes `effects`, `enabled_profiles`,
  `enabled_detectors` or `disabled_detectors`: dropping a profile while
  keeping an effect on one of its detectors is refused. An update that changes
  only other fields still applies. To fix, remove the stale key from
  `effects`, or enable the detector in this policy (add its profile, or list
  it in `enabled_detectors`, and keep it out of `disabled_detectors`). The
  `effects` description says so, and an acceptance test covers both refusals.
  `examples/endpoint-data-protection` fails at plan when an enforced detector
  is not enabled by the policy (disabled, or in no selected profile), with a
  precondition over the profiles' catalog detectors, and the *Keep PII and
  card data out of coding agents* guide explains the rule and the check.
  (ferentin-net/ferentin-platform#3197,
  ferentin-net/terraform-provider-ferentin#37)

- **`ferentin_endpoint_destination_rule` can widen on the first apply after
  upgrading.** If a config removed `device_group_ids` (or an app filter) in
  the past, earlier versions ignored the removal and the rule stayed narrowed.
  This version plans the removal, so the next apply makes the rule apply to
  every device in the tenant (or every app). `terraform plan` warns when this
  happens. Read the plan before applying. See the Fixed entry below.
  (ferentin-net/terraform-provider-ferentin#18)

### Added
- **`ferentin_mcp_governance_settings`**: the tenant's MCP fail posture
  (ferentin-platform GH #3372). `access_fail_posture` and
  `content_fail_posture` (`open` or `closed`) decide what the gateway's
  `tools/call` checks do when they cannot decide; a tenant that never set
  them runs `closed`. `local_require_version_pin` (GH #3475) makes the
  platform refuse to approve a local MCP server that would release every
  version of a package. One per tenant: create adopts the stored settings,
  a posture left out of config is written back as stored, and destroy
  leaves them in force. Opening the content posture needs `policy:rw`, and
  that 403 and a concurrent edit's 409 get their own messages.
- **MCP shim postures on `ferentin_mcp_scope_defaults`** (GH #3448, #3398):
  `local_mcp_via_shim` wraps machine-local HTTP MCP servers (a desktop app's
  `http://127.0.0.1:<port>/mcp`) in `ferentin-mcp --url` so they go through
  admission; `remote_mcp_via_shim` routes the tenant's gateway servers
  through the shim, which binds each call to the device. Each has a
  `_mode` (`report_only` or `enforce`), read-only `_effective_mode` and
  `_off_reason` (the deployment switch or tenant feature that holds it
  off), and the local one a write-only
  `local_mcp_via_shim_acknowledge_readiness`. An unset mode is planned as
  the platform decides it: `report_only` when the posture is off (turning it
  off resets the mode) or, for the local one, being turned on; otherwise the
  stored mode. `ferentin_mcp_scope_defaults_scopes` lists both postures.
- **`credential_protection` on `ferentin_endpoint_policy_settings`**
  (ferentin-platform 0fdeb84c4): `enforce`, the default, denies the shell
  commands that hand an AI agent a raw credential; `report_only` records
  them instead. Sent only when configured. The platform refuses a move to
  `report_only` with 409 until the scope's fleet reads the setting, and
  that refusal is reported as fleet readiness rather than a name clash.
  `ferentin_endpoint_policy_settings_scopes` reports it.
- **`mcp_client_locality` on `ferentin_ai_agent`** (GH #3401): pins every MCP
  grant of the client to `device` or `cloud`, overriding the per-redirect
  answer. The platform clears the override whenever `redirect_uris` change,
  so the provider writes it again after such an update and plans it unknown
  when `redirect_uris` change and it is not configured. Removing it from
  config leaves the override in place. A platform without the endpoint
  reads it as null. The platform authorizes it with `clients:r` /
  `clients:rw`, not `clients:agent:rw`: without `clients:r` it reads as null,
  and setting it without `clients:rw` fails with an error naming the scope.
- **Version pins on local MCP servers** (GH #3475): `ferentin_mcp_local_server`
  reports `version_pin` (`pinned`, `unpinned`, or null for a server with no
  registry package) and `unpinned_packages`, and
  `ferentin_mcp_local_servers` lists `version_pin`. A `VERSION_PIN_REQUIRED`
  refusal names the packages and the fix.
- **`provider_type` and `local_url` on `ferentin_mcp_provider` and
  `ferentin_mcp_providers`**, so the catalog's `LOCAL_HTTP` providers (a
  server inside a desktop app, such as Keynote, Pages and Numbers) can be
  told apart from remote ones.
- **`ferentin_mcp_policy` is the unified MCP policy.** New arguments:
  `targets` (what the policy selects on a device: `host`, `url_prefix`,
  `package`, `argv_template`, `argv_hash`, `argv_contains`, `class`,
  `app_bundle_id`), `applies_at` (`admit`, `call` or `both`, planned as the
  platform defaults it when unset), `mode` (`enforce` or `report_only`),
  `unless` (a deny's exception) and `criteria_combinator`. `provider_instances`
  is optional when targets name something. Read-only `stored_targets`,
  `settings_in_force`, `sibling_of`, `version` and the `managed_by`
  provenance fields. The platform's canonical spelling of target values is
  not drift. Plan-time checks mirror the platform's write check.
- **`ferentin_mcp_route`**: sends an MCP server a device starts through
  Ferentin. A local target is wrapped by `ferentin-mcp`; a remote one is
  rewritten to the gateway (`steer_to_url`, or the scope's own gateway).
- **`ferentin_mcp_scope_defaults`**: what a local MCP server or tool meets
  when no MCP policy applies, for the tenant default or one device group.
  It covers `server_approval`, `unattributed` (servers started outside an
  identified AI agent), and tool vetting (`tool_vetting_mode`,
  `tool_vetting_risk_policy`, `tool_vetting_approval_config`). Each default
  has a mode, so it can be rehearsed with `report_only`. It also sets
  `agent_evidence_floor` (ferentin-platform#3256 item 4): how strongly a
  device must have verified the AI agent before a local MCP grant that names
  the agent applies (`off` by default, which credits none; `inherit` on a
  group). Read-only `agent_evidence_floor_source`. The resource shares
  the posture row, and its version, with `ferentin_endpoint_policy_settings`.
  A write that finds the row's version moved retries once when the fields it
  owns are unchanged, so the two can live in one apply. Destroy leaves the
  defaults in force.
- **List data sources for the unified MCP policy**: `ferentin_mcp_policies`
  (every MCP policy, remote and local, `report_only` and `· local` siblings
  included, read across all pages), `ferentin_mcp_routes` and
  `ferentin_mcp_scope_defaults_scopes` (the tenant default plus each device
  group with its own posture row). Each item has an `import_id`, and
  `examples/endpoint-adopt-existing` now generates import blocks from them
  instead of sending you to the console for IDs.
- **`ferentin_endpoint_sandbox`**: the tenant's agent sandbox policy. It sets
  which AI tools get Ferentin's sandbox written into their settings, the
  folders their commands may write or must not touch, and the domains they
  may reach. Destroy stops writing the sandbox into every tool.
- **`ferentin_endpoint_destination_rule`**: `catalog_roles` narrows an
  `ai_provider` rule to some of the agent's catalog host roles (for example
  the model API without the auto-updater), and `test_rule` marks a rule as a
  test.
- **`ferentin_mcp_server`**: write-only `acknowledge_subject_rekey`, to
  proceed with a change that moves the server to a different issuer when the
  platform refuses it with `signer_change_rekeys_users`.

- **Guide and example: PII and card data on managed endpoints.**
  [`examples/endpoint-data-protection/`](examples/endpoint-data-protection/)
  is an endpoint-only `ferentin_data_protection_policy` with the `US_PII` and
  `FINANCIAL` profiles on prompts, tool calls and tool output. SSN, passport,
  driver's license, card, CVV, routing and IBAN detectors move from `log` to
  `block` with one variable, and everything else is logged. The *Keep PII and
  card data out of coding agents* guide covers what devices enforce
  differently from the gateway (`redact` stops a prompt or tool call),
  why `US_ITIN` is gateway-only, why criteria withhold the policy from
  devices, and how to verify a block on a Mac.
- **New resource `ferentin_mcp_local_server`**: approve or block a local
  (stdio) MCP server so managed devices run it governed, through `ferentin mcp
  local` (ferentin-platform#2126, IaC-ready in #3188). Create one from exactly
  one of `argv_template` (with `display_name`; `*` matches one argument) or
  `catalog_slug`; it is approved on creation, and `status` and `argv_template`
  change in place with `If-Match`. Import manages the verdict of a server a
  device reported, too. The platform keeps such a server, so destroying it
  stops managing it with a warning instead of failing. A create that collides
  with a registered server says to import it. `ferentin_mcp_local_servers`
  lists every server, and `examples/endpoint-adopt-existing` imports the ones
  created in the console. The *Govern MCP servers* guide and
  `examples/endpoint-mcp-servers` approve a local server with it, instead of
  sending readers to the admin console.
- **New resource `ferentin_endpoint_agent_approval`**: approve (`report_only`)
  or deny (`block`) one catalogued AI agent (`claude-code`, `cursor`,
  `openclaw`, …) on managed devices, optionally narrowed to device groups
  (platform#2275). An agent with no decision falls through to
  `unapproved_agent_action`. The platform writes decisions with an upsert, so
  Create refuses a slug that already has one and says to import it rather than
  overwriting a console decision. `plan` warns when destroying an approval
  would deny the agent under a `block` default, and when removing
  `device_group_ids` widens a decision to every device. A decision whose
  stored scope the platform cannot read (`scope_unreadable`) is in force on no
  device; the provider plans an update that writes the configured scope back.
  `ferentin_endpoint_agent_approvals` lists every decision, and
  `examples/endpoint-adopt-existing` now imports them too.
  `examples/endpoint-fleet` approves `claude-code` and `cursor` everywhere
  (`approved_agents`), ahead of the stage that blocks unapproved agents.
- **List data sources for the endpoint surface**: `ferentin_device_groups`,
  `ferentin_endpoint_destination_rules`, `ferentin_endpoint_mcp_rules` and
  `ferentin_endpoint_policy_settings_scopes` return every object of that kind
  in the tenant, whoever created it. Rules come in evaluation order. Every
  item carries `import_id` (what the resource's `import` block takes) and
  `managed_by` / `last_modified_by`. The new
  [`examples/endpoint-adopt-existing/`](examples/endpoint-adopt-existing/)
  uses them to print an `import` block for each object created in the console
  that no Terraform configuration has written since, and the *Bring an
  existing endpoint policy under Terraform* guide now starts there instead of
  with `curl` against the admin API.
- **Guides and examples: MCP servers and tool calls on managed endpoints.**
  [`examples/endpoint-mcp-servers/`](examples/endpoint-mcp-servers/) blocks
  unvetted remote MCP hosts, steers sanctioned ones to
  `<mcp_gateway_url>/mcp/<server-slug>`, blocks known-bad local packages, and
  sets the unapproved-MCP action and the unvetted-local-tool risk policy.
  [`examples/endpoint-tool-call-guardrails/`](examples/endpoint-tool-call-guardrails/)
  blocks exfiltration commands fleet-wide and the shell tool on a pilot group,
  in `shadow` until the pilot group's own posture row moves to `enforce`. The
  *Govern MCP servers on managed endpoints* and *Block risky tool calls from
  coding agents* guides walk through each, including why a local `allow` runs
  a server ungoverned and what `enforce` does not cover. A third guide,
  *Bring an existing endpoint policy under Terraform*, imports device groups,
  rules and posture rows configured in the console with `import` blocks and
  `-generate-config-out`, lists the plan differences that matter, and notes
  that the console keeps reorder arrows on an imported rule because
  `managed_by` stays `console`.
- **Example and guide: approved AI on managed endpoints.**
  [`examples/endpoint-approved-ai/`](examples/endpoint-approved-ai/) allows
  Anthropic, pins OpenAI to the ChatGPT desktop app by Apple Team ID, blocks
  OpenAI from every other app and blocks DeepSeek, with the tenant-default
  posture as the fallthrough. The new *Approve AI apps on managed endpoints*
  guide (`docs/guides/`) walks through it rule by rule, and is the first doc
  to say that `apply` only stages endpoint policy: devices pick it up after
  an activation in the admin console.
- **New resource `ferentin_endpoint_mcp_rule`**: allow / block / steer for
  MCP servers and tool calls on managed devices, matched by `host` /
  `url_prefix` (remote servers), `package` / `argv_contains` (local servers),
  `tool_name` / `command_binary` (tool calls) or `tool_behavior` (`shell`,
  `file_read`, `file_write`). Evaluated first-match-wins by `priority`. The
  platform's cross-field rules fail at plan: call-time and behaviour rules
  are `block` only, `steer_to_url` belongs on a remote steer, and a local
  `allow` cannot be narrowed by device groups or criteria yet. The platform
  normalizes match values (`host` lowercased on every rule, `allow` / `steer`
  values fully canonicalized); `match_values` keeps your spelling and the
  computed `stored_match_values` the platform's, so that does not show as
  drift. Read-only `enforcement` reports whether the fleet
  enforces the rule. `terraform plan` warns when an apply removes a rule's
  `criteria`, `device_group_ids` or `app_bundle_ids`, since each of those
  widens it. (ferentin-net/ferentin-cli-app#313)
- **`ferentin_data_protection_policy` can target enrolled endpoints.** New
  `apply_to_tool_input`, `apply_to_prompt_input` and `apply_to_tool_output`
  (each default `false`), `tool_output_unscanned_action` (`pass` / `withhold`,
  default `pass`), `device_group_ids` (empty = every device), and a computed
  `endpoint_effect_mapping` showing how each authored effect is enforced on a
  device (`tokenize` never reaches one). Removing `device_group_ids` from
  config clears the targeting rather than keeping the old list.
  (ferentin-net/ferentin-platform#2872)
- **`ferentin_data_protection_policy` can protect A2A traffic.** New
  `apply_to_a2a_input` and `apply_to_a2a_output` scan what is sent to A2A
  agents and what they return, and `a2a_unscannable_file_action` (`block` /
  `pass_and_count`) decides what happens to a file that cannot be scanned.
  Also new: `tool_input_unscanned_action` (`allow` / `block`), for an MCP tool
  call whose arguments were too large to scan whole (Claude Code and Cursor
  only). Unlike the endpoint scopes, these four keep the stored value when
  omitted, so values set in the admin console survive upgrading the provider;
  a new policy gets the platform's defaults (`false`, `false`, `block`,
  `allow`). Removing one from config does not reset it; set it explicitly.
- **`ferentin_endpoint_policy_settings` manages more of the posture.** New
  `unapproved_agent_action` (`report_only` / `block`),
  `local_mcp_block_enabled`, `unnamed_flow_block_enabled`,
  `unnamed_flow_exempt_cidrs`, `doh_resolver_hosts` and `doh_resolver_ips`.
  Like `hook_rule_enforcement`, each keeps the stored value when omitted, so
  values set in the admin console survive an apply; `[]` clears a set. The
  three lists are sets (order and duplicates don't matter). The platform
  normalizes them (lowercased hosts, canonical IPs and CIDRs); your spelling
  is kept in state, a change made outside Terraform still shows as drift, and
  a value the platform did not store fails the apply. Turning on the local-MCP or unnamed-flow block, or
  authoring a DoH list, needs the fleet on an agent that supports it.
  `local_mcp_approval_config` takes the approval routing as JSON
  (`jsonencode({...})`), so nothing in the platform's config can be dropped
  by a partial model; a formatting difference from the platform's stored form
  is not drift, and a key this provider does not know (or in the wrong case)
  fails at plan.
  Clearing it is done in the admin console.
- **`ferentin_endpoint_policy_settings` manages call-time MCP rule enforcement
  and the local MCP risk policy.** New `hook_rule_enforcement` (`shadow` /
  `enforce`) and, on the tenant default only, `local_mcp_risk_policy` with an
  action per risk tier. Both keep the stored value when omitted, so values
  set in the admin console survive an apply. Moving a scope to `enforce`
  fails with a fleet-readiness error until its devices can enforce
  call-time rules.
- `SECURITY.md`: how to report a vulnerability, how to verify a release's
  signature, and what the provider does with secrets and TLS.
- **`ferentin_mcp_server` can configure enterprise-managed authorization.**
  New `ema_federated_identity_provider_id` (required by the platform for
  `ema_federated`), `ema_resource_client_id` (the client registration at the
  upstream's resource authorization server), and a computed
  `has_resource_client_secret`. The resource client's secret goes in `env` as
  `ema_resource_client_secret`. Before this, `ema_federated` and
  `ema_ferentin` were accepted strategies with nothing to configure them.
- `ferentin_mcp_server.upstream_scopes_override`: the space-delimited scopes
  requested on a token exchange or mint, for any strategy. EMA servers need it
  because the upstream does not advertise them.
- `ferentin_workload_oauth_client.send_resource_parameter`: set `false` for an
  authorization server that rejects an unexpected RFC 8707 `resource`. The
  platform defaults it to `true`.
- `ferentin_workload_identity_provider` accepts `cloud_provider = "cursor"`
  (Cursor Cloud Agents), with a computed `cursor` discriminator. The plan
  **fails** unless `cloud_config` carries a bounded `allowed_team_ids`. Cursor
  mints tokens for any audience, so the authorization server rejects every
  token from a Cursor provider without one, but the admin API accepts that
  config. Without this check the apply would succeed and leave a provider
  that can never authenticate anything.

### Fixed
- **`ferentin_mcp_server_from_card` no longer takes over a provider it did
  not create.** The platform keys a card import on the card's slug (the last
  segment of its `name`) and merges a card whose slug the tenant already has
  into that provider and its server. Create took the merged pair into state,
  so the next destroy deleted a provider and server created elsewhere, such
  as in the console. Create now looks the slug up first and refuses with the
  `terraform import` id, writing nothing. If another writer imports the same
  slug in between, Create refuses on the import's result and saves no state.
  An update whose re-import lands on another provider is refused. A
  `card_json` whose `name` gives a new slug now replaces the resource,
  instead of re-importing onto a different provider and leaving the old pair
  behind.
- **`ferentin_device_group` refuses a `source` the platform rejects, at
  plan.** The platform accepts `manual` and `jamf_smart_group` only; the docs
  suggested `scim` and `mdm`, which failed at apply with a bare 400. The
  `ferentin_device_groups` data source documents the same two values.
- **Examples work against the live platform.** Each one was planned, and the
  ones that create only inert objects were applied and destroyed against a
  development deployment. Fixed:
  - `ferentin_device_group`, `complete` and `endpoint-fleet`: `source = "mdm"`
    became `jamf_smart_group`.
  - `ferentin_otel_sink` and `ferentin_otel_sink_provider` looked up an
    `otlp` catalog slug that does not exist; they use `honeycomb`, and a
    generic collector sink leaves `provider_slug` unset.
  - `ferentin_edge_site` declared `prod-us-east-1a` twice, so the file could
    never apply.
  - The three `server-card.json` files had a description over the MCP
    schema's 100-character limit, which the import refuses.
  - `ferentin_mcp_server_from_card` declared two resources for one card; it
    now declares one.
  - `ferentin_mcp_provider` set an internal `default_url`, which the platform
    refuses. The example leaves it unset, and the attribute's docs say a
    default URL must be a public endpoint that resolves, with a private
    upstream going on an `edge_routed` `ferentin_mcp_server`.
    `ferentin_ai_agent`'s `jwks_uri` docs give the same rule.
  - The `ferentin_mcp_provider` data source looked up a truncated
    placeholder id; it now finds the id by slug through
    `ferentin_mcp_providers`.
- **`ferentin_mcp_policy` accepts a `deny` with `targets` that lists tools.**
  A deny refuses only the tools it names, on device targets too
  (ferentin-net/ferentin-platform#3259), so the plan-time check that refused
  tools beside any target now holds for an `allow` only. Two shapes the
  platform refuses are caught at plan instead: a deny whose tools are all
  `slug:tool` entries beside device targets (`deny_target_slug_only`), and a
  deny naming tools beside `app_bundle_id` targets (`deny_apps_tools`). The
  `effect` tool lists are documented, and the resource example gains a
  read-only package. Docs no longer limit the group posture delete refusal
  to scopes migrated to MCP policies (it holds in every scope now), and
  `agent_evidence_floor` names the console's **AI agents on local servers**
  switch.
- **A rate-limit error says which budget refused the apply, and whether
  `-parallelism=1` helps.** The platform now marks the tenant's hourly write
  budget, and one principal's share of it, as write-wide (`scope="writes"`,
  ferentin-platform#3335). Such a refusal stops every create, update and
  delete until the budget refills, so the diagnostic says to wait rather
  than serialize. The SDK transport also holds every other write while a
  write-wide budget is spent, instead of letting each of Terraform's
  parallel writers be refused in turn. Reads are not held. The provider
  overview gains a *Rate limits* section saying the same.
- **Destroying a device group's `ferentin_endpoint_policy_settings` no
  longer fails where MCP policies have replaced endpoint MCP rules.** The
  platform now refuses that delete while the group's MCP scope defaults
  differ from the tenant's (`posture_field_moved`, ferentin-platform#3256
  item 9). The provider warns, names the fields, and drops the resource from
  state, leaving the row in force. Deleting the device group removes the row
  with it, so a `terraform destroy` of a config that manages the group
  finishes.
- **`ferentin_mcp_local_server` checks `argv_template` the way the platform
  does.** A single absolute path, such as
  `["/Applications/1Password.app/Contents/MacOS/1password-mcp"]`, is now
  accepted; the provider used to require two tokens. A `*` as the first
  token, a one-token bare program name, fewer than two literal tokens, an
  empty token and more than 64 tokens fail at plan rather than at apply.
- Removing `criteria`, `unless` or `description` from a `ferentin_mcp_policy`
  now clears it on the platform. The update keeps omitted fields, and the
  provider used to omit them.
- `ferentin_mcp_policy` deletes with the state version as `If-Match`, so a
  concurrent console edit is a 412 instead of a silent delete.
- `ferentin_mcp_policy` sends `targets` only when there are some to write or
  clear. The platform refuses any `targets` field, `[]` included, without
  `policy:rw`, so an `mcp:policies:rw` principal could not manage a
  gateway-only policy.
- `ferentin_mcp_server_from_card` sends `priority` with the card import, so a
  new instance is created with it in one write. Before
  ferentin-net/ferentin-platform#3318 the platform ignored priority on both
  the import and the follow-up server update, so it stayed at 10 and every
  plan showed it changing. The follow-up update still sets it when the import
  did not (a re-import that adopts an existing instance, or an older
  platform), and it needs a platform with #3318 to stick.
- `ferentin_endpoint_sandbox` can be created again after a destroy. Destroy
  saves a policy that enables nothing, and Create now adopts that shape
  instead of refusing it as an existing policy.
- The acceptance fixture's MCP provider uses a public `default_url`. The
  platform now refuses a private one (ferentin-net/ferentin-platform
  66bca30d2), which failed every test built on it.

- **An update no longer plans `managed_by`, `managed_by_client_id` and
  `managed_by_module` as `(known after apply)`.** The platform sets them once,
  at create, and never changes them, but nine resources re-planned them on
  every update, which read as if an apply could change who created the object.
  They now keep their state value (`UseStateForUnknown`), as `ferentin_ai_agent`
  and `ferentin_mcp_provider` already did, and a unit test holds every
  resource to it.
- **`examples/endpoint-fleet` no longer allows a local MCP package.** A local
  `allow` runs the server outside Ferentin, ungoverned. Rung 20 now blocks
  known-bad local packages (`blocked_local_mcp_packages` replaces
  `allowed_local_mcp_packages`), and the README says to approve internal local
  servers in the admin console instead. The `ferentin_endpoint_mcp_rule`
  example says the same beside its `allow`.
- **`ferentin_otel_sink` works against platforms with write-only sink headers.**
  The platform now stores header values encrypted and returns each one as
  `********` (ferentin-platform#3095). Without this, an apply that set
  `headers` failed with "Provider produced inconsistent result after apply",
  and every refresh planned to change them back. The provider keeps the
  configured value for a header the platform returns masked, so drift is
  detected on header names only. `headers` is now `Sensitive`. After an
  import the values read as `********` until the next apply sends the
  configured ones.
- **Endpoint steering is MCP-only, through the public edge, and the docs now
  say so.** They described `steer` on `ferentin_endpoint_destination_rule` as
  pointing devices at a service-edge. Destination steering is not available
  yet: only MCP traffic is steered, through the tenant's public edge,
  `https://<tenant-short-name>.mcp.ferentin.net/v1` (the `mcp_gateway_url` on
  `ferentin_endpoint_policy_settings`, and the base of `steer_to_url` on
  `ferentin_endpoint_mcp_rule`). `plan` now warns on a destination `steer`
  rule; it still plans. The `endpoint-fleet`, `complete` and destination-rule
  examples allow their sanctioned providers instead of steering them, and
  `endpoint-fleet`'s `steered_providers` and `service_edge_url` variables are
  replaced by `sanctioned_providers`. OpenAI is no longer on that fleet-wide
  list, so the legal carve-out is the only way to it.
- **`ferentin_endpoint_destination_rule` refuses a destination host the
  endpoint agent cannot read, at plan.** The agent checks every host when it
  reads a policy and refuses the tenant's whole endpoint policy over one bad
  host, keeping its last-known-good policy on every device. A scheme, port,
  path, space, `*` anywhere but a leading `*.`, an empty label or a 64-character
  label now fails at plan, as does a rule with more than 64 hosts. The check is
  the agent's own grammar, pinned by a copy of the platform's
  `destination-host-vectors.json` (ferentin-net/ferentin-platform#3102).
  **A config that applied before may now fail at plan**: correct the host
  before upgrading. Such a host already governed nothing: cp-server ships the
  rule without it, and drops a host rule left with none.
- **Mixed-case destination hosts no longer fail the apply.** The platform now
  stores `destination_hosts` trimmed and lowercased; the provider keeps your
  spelling when the platform stored exactly its normalized form.
- **Docs: a bare destination host matches that host only**, not its
  subdomains (ferentin-net/ferentin-platform#3103). The examples use
  `.example.com` for a domain and its subdomains, because endpoint agents
  without ferentin-net/ferentin-endpoint#1246 refuse `*.example.com`.
- **`ferentin_endpoint_destination_rule` no longer erases a device posture
  condition set in the admin console.** The platform's update is a full
  replace, and the provider never sent `posturePredicate`, so every apply that
  touched a rule stored it as NULL. A rule meant for compliant devices then
  applied to every device it targets, and the plan showed nothing. The new
  `posture_predicate = { require_compliant = true }` attribute is sent on
  every create and update, and a condition set outside Terraform reads into
  state. **`terraform plan` fails when a rule has a condition and the config
  omits `posture_predicate`**, since applying would widen the rule: write
  `{ require_compliant = true }` to keep it, or `{ require_compliant = false }`
  to remove it (which warns), after which the attribute can be left out (one
  no-op update). A plan with `-refresh=false` cannot see a condition set since
  the last refresh, so refresh before applying.
  (ferentin-net/terraform-provider-ferentin#20)
- **`ferentin_endpoint_destination_rule`: removing `description`,
  `destination_hosts`, `app_bundle_ids`, `app_signing_ids`, `app_team_ids` or
  `device_group_ids` from config now clears it.** These attributes were
  Optional + Computed, so removing one planned no change: a rule that dropped
  `device_group_ids` stayed narrowed to the old groups, and the platform
  cleared the field later, on an unrelated apply that did not show it. They
  are now Optional only, as on `ferentin_endpoint_mcp_rule`. **This changes
  how an existing config behaves:** after upgrading, a config that removed one
  of these attributes plans the clear it skipped before. Read the plan before
  applying, especially for `device_group_ids`, where the clear widens the rule
  to every device in the tenant. `terraform plan` warns when an apply removes
  `device_group_ids`, `app_bundle_ids`, `app_signing_ids` or `app_team_ids`
  from a rule that has them, the same way it warns about removing `criteria`.
  A rule whose state holds an empty list or `""` for an attribute the config
  omits may also plan a one-time update from `[]` / `""` to null; that update
  changes nothing on the platform, and does not warn.
  (ferentin-net/terraform-provider-ferentin#18)
- **Every example now passes `terraform validate`, and CI checks it.**
  `TestExamplesValidate` validates each directory under `examples/` against
  the provider's schema, on Terraform 1.11 and latest. It found eight that did
  not validate: five snippets referenced resources they never declared, two
  read files that were not in the repo (`prompts/system.md`,
  `server-card.json`), and `mcp-multi-server` put a reserved `.example.com`
  host on a public deployment, which the provider refuses at plan time. The
  snippets now declare what they use or take it as a variable, the files are
  added, and `mcp-multi-server` routes through an edge site.
- Examples: `ferentin_mcp_server` used `upstream_auth_strategy =
  "oauth2_shared"`, which is not a strategy, and a reserved `*.example.com`
  host on a public deployment. `ferentin_otel_sink` used lowercase
  `sink_type` / `protocol` values. None of them passed `terraform validate`.
- The `endpoint` and `auth_url` descriptions now say `https://` is required
  (`http://` only on a loopback address), matching the refusal above.
- Takes ferentin-cli-app `ae8c474`, regenerated from the current admin-api
  spec. Springdoc had renumbered the workload OAuth client's get/update/delete
  operations so the SDK's old names addressed `workload-aws-identities`; the
  SDK now calls the right ones.

### Changed
- **`ferentin_mcp_policy`'s docs allow an AI agent condition on a remote
  server.** Since ferentin-platform GH #3390 token issuance reads the agent,
  so the platform accepts `subject.agents` on a policy that names a remote
  server: a deny applies to a device-bound shim token's verified agent and
  to another client's catalog agents, and a grant is credited only for a
  device-bound shim token at the scope's `agent_evidence_floor`. A
  `device.group_id` condition is still local only. The
  `agent_evidence_floor` docs say it now applies to those remote grants too.
- **The provider overview indexes the provider.** `docs/index.md` (the
  Registry's landing page for the provider) now lists the guides, and every
  resource and data source grouped by area: AI gateway, managed endpoints,
  identity and telemetry. Its summary mentions AI-agent decisions.
  `TestDocsIndexListsEverything` fails when a resource, data source or guide
  is added without a link there.
- **`ferentin_otel_sink.has_credentials` is deprecated.** The platform removed
  sink credentials as a separate resource; a sink's credentials are its
  headers. The attribute is now true when the sink has any header. Use
  `length(headers) > 0`.
- **A profile's `insecure: true` overruled by the managed configuration now
  says so.** When the managed layer sets `insecure: false`, or exists and
  cannot be read, the provider emits a warning naming why, instead of leaving
  a bare certificate error to be read as a broken endpoint.
- The `auth_url` descriptions gave the per-tenant subdomain form as
  `https://<tenant>-sso.auth.<domain>`, a shape that does not exist; it is
  `https://<tenant-shortname>.auth.<domain>`.
- Takes ferentin-cli-app `41c9821` (#194-#218). Provider-visible besides the
  above:
  - A profile's `insecure: true` now covers exactly its own endpoint's origin
    (scheme, host and port); it no longer extends from `http://h` to
    `https://h`.
  - A profile whose issuer's discovery document names a non-loopback
    `http://` token, authorization or JWKS endpoint is refused on the first
    token refresh, the first API call, rather than at configuration.
  - Redirects that would carry a credential are followed only within an
    origin, or from port 80 to 443.
  - Error bodies from the platform are bounded and sanitised.

- **`ferentin_llm_provider_instance` renamed to `ferentin_llm_provider`.**
  The longer name was awkward in CLI/HCL alike; the new noun matches
  the `admin llm-providers` CLI surface and the same parallel as
  `ferentin_mcp_provider` (resource) vs `data "ferentin_mcp_provider"`
  (data source). Companion to ferentin-cli-app commit
  [`f7cc682`](https://github.com/ferentin-net/ferentin-cli-app/commit/f7cc682),
  which renames the CLI noun `admin llm-provider-instances` →
  `admin llm-providers` and frees the MCP tool `list_llm_providers` for
  tenant-scoped use (the global catalog tool is now
  `list_catalog_llm_providers`).

  The new name collides with the existing data source
  `ferentin_llm_provider` only at the symbol level — Terraform's block
  type disambiguates `resource` from `data` (same pattern AWS uses for
  `aws_iam_policy`).

  Migration:
  1. Update HCL blocks from `resource "ferentin_llm_provider_instance"`
     to `resource "ferentin_llm_provider"`.
  2. Update interpolation refs from `ferentin_llm_provider_instance.X`
     to `ferentin_llm_provider.X`.
  3. Run `terraform state mv 'ferentin_llm_provider_instance.X'
     'ferentin_llm_provider.X'` for each renamed resource.
     - For resources with `count =`, append `[i]` on both sides:
       `terraform state mv 'ferentin_llm_provider_instance.X[0]'
       'ferentin_llm_provider.X[0]'`.
     - For `for_each =`, append `["key"]` on both sides.
     - For module-nested resources, prefix `module.NAME.` on both
       sides.
  4. Run `terraform plan` to confirm no diff.
  5. Maintainers / fork operators: re-run `tfplugindocs generate` after
     pulling this change so the stale `docs/resources/llm_provider_
     instance.md` ghost is removed from local working copies (the file
     was renamed via `git mv`; a clean checkout doesn't need this, but
     in-place rebases can leave the old path behind).

  No schema attributes changed; the underlying REST URL
  (`/admin/tenants/{tid}/provider-instances`) and DB table
  (`llm_provider_instances`) are unchanged. SDK type
  `LLMProviderInstancesAPI` keeps its name for platform alignment.
- **`insecure_skip_verify` is refused where the machine's managed (MDM)
  configuration sets `insecure: false`**, and also where a managed
  configuration exists but cannot be read. This matches the CLI, which refuses
  `--insecure` on such a machine. `terraform plan` fails with an error on
  `insecure_skip_verify` rather than connecting unverified. This applies to
  every auth mode, not only `profile`.
- **A profile's `insecure` covers only that profile's own endpoint.** It no
  longer applies to an endpoint set in HCL or `FERENTIN_ENDPOINT`, or to the
  issuer the profile's tokens refresh against, which is a different host. If a
  local stack's issuer has a self-signed certificate, set
  `insecure_skip_verify = true`, or trust the stack's CA.

### Security
- **`SSL_CERT_FILE` and `SSL_CERT_DIR` no longer replace the macOS and
  Windows certificate store.** Go 1.27 made them replace it by default, so a
  CA file and a proxy in the environment terraform runs in could intercept the
  auth server and the admin API. `go.mod` now sets
  `godebug x509sslcertoverrideplatform=0`, as ferentin-cli-app does
  (ferentin-cli-app#318 item 7); a dependency's `godebug` line does not reach
  this binary. A corporate CA must be installed in the system store. On Linux
  these variables are still the trust store, as they always were. A local
  `go.work` must repeat the line (DEVELOPMENT.md).

  This is a default, not a lock: `GODEBUG=x509sslcertoverrideplatform=1` in
  terraform's environment restores Go's behaviour, and whoever controls that
  environment controls this either way. The provider says so: it adds a
  warning when that `GODEBUG` and `SSL_CERT_FILE` or `SSL_CERT_DIR` are both
  set on macOS or Windows.
- **Took the ferentin-cli-app SDK with the #183 TLS and redirect fixes**
  (`98aeb93`):
  - Certificate verification is never skipped for a Ferentin production
    host, checked at the TLS handshake. This covers the connection actually
    made, so a profile refresh against a production-issued token's issuer
    stays verified even when `insecure_skip_verify` is set for a dev edge.
  - A profile's endpoint and `insecure` now honour the machine's managed
    (MDM) configuration first, as the CLI does (#183 M6). A user's own
    `insecure: true` no longer beats a managed `insecure: false`.
  - The admin SDK follows a redirect only within its own origin, so a 3xx
    cannot carry the admin token to another host (#183 M2).
  - `google.golang.org/grpc` stays at 1.83.2. An intermediate SDK build would
    have raised it to 1.84.0, which carries
    [GO-2026-6443](https://pkg.go.dev/vuln/GO-2026-6443) (server panic on a
    missing `:authority`/`Host` header), reachable here through the plugin's
    own gRPC server and with no fixed release. `govulncheck ./...` reports
    **no vulnerabilities**.
- **TLS is decided per destination, and the managed configuration outranks
  the provider's own opt-in** (ferentin-cli-app#190). Before this,
  `insecure_skip_verify` or `FERENTIN_INSECURE_SKIP_VERIFY=1` still turned
  verification off on a machine whose managed configuration said
  `insecure: false`, and one setting covered both the admin API and the issuer
  the profile's tokens refresh against. See BREAKING CHANGES for what this
  means for your configuration.
- **Upgraded two modules with reachable vulnerabilities**, both confirmed by
  `govulncheck` as reachable from this provider's own call graph (not merely
  present in the module graph):
  - `google.golang.org/grpc` 1.81.1 → 1.82.1 — [GO-2026-6061](https://pkg.go.dev/vuln/GO-2026-6061),
    xDS RBAC authorization engine + HTTP/2 handling. Reached via
    `providerserver.Serve` → `transport.http2Server`, i.e. the plugin's own
    gRPC listener.
  - `golang.org/x/text` 0.38.0 → 0.40.0 — [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970),
    infinite loop on invalid input in `norm`. Reached via `fmt.Sprintf` in the
    DLP profile data source.

  `golang.org/x/net` (0.56.0 → 0.57.0) and `golang.org/x/crypto`
  (0.53.0 → 0.54.0) came along as transitive requirements of those two.
  `govulncheck ./...` now reports **no vulnerabilities**.

### Added
- **`ferentin_ai_agent` now exposes `version` and uses optimistic concurrency.**
  The attribute is threaded as `If-Match` on Update and Delete, so a concurrent
  admin-console edit is rejected with 412 instead of being silently clobbered.
  This was the last IaC-managed resource carrying provenance attributes but no
  optimistic-concurrency guard.

  Requires an admin-api carrying the platform fix that added `version` to the
  OIDC-client projection (ferentin-platform#2061). Against an older admin-api
  every read of an OIDC client returned `version = 0`, which is why this could
  not be wired before: the second update of any agent would have failed with a
  permanent 412 — the same failure `ferentin_mcp_policy` hit when it sent a
  hardcoded `W/"0"`.

  Existing state gains the attribute on the next refresh; no configuration
  change is needed. One edge: applying with `-refresh=false` on the very first
  run after upgrading reads `version` as `0` from pre-upgrade state, which will
  412 for any agent that has already been updated once. Refresh once (the
  default) and it resolves itself.

- **Three endpoint-policy resources** — governance for AI traffic on managed
  devices via the macOS endpoint agent. Platform #2038 (built on #2010 / #2018).
  - **`ferentin_device_group`** — the policy-scoping unit the other two target.
    Added first so `device_group_ids` can be a reference
    (`ferentin_device_group.contractors.group_id`) rather than a hardcoded UUID
    that is unreferenceable, unimportable, and stale the moment a group is
    recreated. Exposes `version` plus the four `managed_by*` provenance
    attributes and threads the version through Update/Delete as `If-Match`,
    once platform migration 1217 gave `device_groups` the IaC-readiness columns
    (platform #2040 item 2 — before that, writes were last-write-wins).
    Requires `devices:groups:rw` (narrow, group-CRUD-only — held by the
    seeded `ferentin.iac.operator` role as of platform migration 1215) or the
    broad `devices:rw`. Prefer the narrow scope: `devices:rw` also grants
    device status transitions, per-serial certificate revocation, and forced
    re-enrollment.
  - **`ferentin_endpoint_destination_rule`** — allow / block / steer per AI
    provider or explicit host, scoped by macOS app code identity
    (`app_bundle_ids` / `app_signing_ids` / `app_team_ids`) and device group.
    Full CRUD with `If-Match` optimistic concurrency and the four `managed_by*`
    provenance attributes. Cross-field rules (`ai_provider` ⇒ `catalog_slug`,
    `host` ⇒ `destination_hosts`, `steer` ⇒ `steer_to_url`, https-only URLs)
    are validated at **plan** time via `ValidateConfig` rather than surfacing as
    an opaque 400 at apply. Subject scoping is authored with a `criteria` block
    (see below).
  - **`ferentin_endpoint_policy_settings`** — endpoint posture, either the
    tenant default (omit `device_group_id`) or a per-group override. The
    platform API is upsert-only, which drives three documented deviations:
    Create may **adopt** a pre-existing row (`managed_by` still reports the
    original creator, so adoption shows as drift); Read lists `/settings` and
    filters on `device_group_id` because there is no GET-by-id; and
    `terraform destroy` on the tenant-default row is a **no-op that drops it
    from state and leaves it enforcing**, because the platform refuses to delete
    a row every device — including ungrouped ones — resolves through. A warning
    diagnostic names the still-active posture and the explicit two-step needed
    to stand enforcement down.

    This is fail-closed on purpose. Resetting to the permissive defaults would
    be reachable by ordinary refactoring — removing a resource block or dropping
    a module runs Delete just as `terraform destroy` does — and would silently
    move a fleet from "quarantine unapproved MCP servers, allowlist AI
    destinations" to "observe only", arriving on-device as a routine bundle
    update. It follows the precedent for adopted singletons a provider cannot
    delete: `aws_default_vpc` drops state and touches nothing;
    `aws_default_security_group` resets to *maximally restrictive*. Neither
    resets to permissive. A group override, which the platform *can* delete, is
    genuinely deleted and the group falls back to the tenant default.

- **`criteria` on `ferentin_endpoint_destination_rule`** — user/department ABAC
  scoping is now authorable from Terraform, replacing the read-only
  `criteria_json` passthrough that only *preserved* what the console wrote
  (platform #2040 item 1). A Terraform-only shop can now express "legal may use
  ChatGPT" without touching the admin console. The block is the same shape as
  the one on `ferentin_llm_policy` / `ferentin_mcp_policy` /
  `ferentin_data_protection_policy`, plus the rule's own `criteria_combinator`
  for how GROUPS combine.

  Two things worth knowing before you write one:
  - **Removing criteria widens the rule.** Criteria narrow a rule to a
    population, so a config that drops the block turns "legal may use ChatGPT"
    into "everyone may". `terraform plan` shows the removal and the provider
    adds a warning naming the rule and the group count. Unlike `criteria_json`,
    criteria authored in the console are no longer preserved for you —
    Terraform owns the field now.
  - **Not yet enforced on-device.** The endpoint agent ships criteria in the
    policy bundle but refuses to match a rule that has them until the on-device
    user principal lands (platform #2014). That is fail-closed for `allow` and
    `steer`; a criteria-scoped `block` does not block.

  `criteria_json` is removed rather than deprecated — it never appeared in a
  tagged release.

- **`model_constraints` on `ferentin_llm_provider`** — nested
  `{ mode = "allowlist", models = [...] }` attribute that pins an
  instance to a specific set of catalog models. Persisted on the
  platform as `provider_config.model_constraints` (JSONB); echoed back
  on Read so drift detection works. See the resource example for a
  GPT-5.5-only configuration.

### Changed
- **One shared `criteria` implementation across all four resources that have
  one.** `ferentin_llm_policy`, `ferentin_mcp_policy`, and
  `ferentin_data_protection_policy` each carried a near-identical private copy
  of the schema, models, and both conversion directions; adding
  `ferentin_endpoint_destination_rule` as the fourth caller made that a copy too
  many (platform #2040). The schema, attribute names, and semantics are
  unchanged for the three existing resources — the extraction is deliberately
  behaviour-preserving, and the only generated-doc changes are wording.

  Three small behaviour changes come with it. Two move a server-side rejection
  to plan time:
  - `conditions` must now have at least one entry, mirroring `@NotEmpty` on the
    platform's `PolicyCriteria`. A group with none has no defined truth value;
    the three policy resources would 400 on it at apply.
  - A criteria block whose `value` fails to convert can no longer be silently
    dropped from the request. Previously the diagnostic was discarded when *no*
    criteria converted, which sent a policy with no criteria at all — i.e. one
    that matches everyone.

  And one is endpoint-only: `criteria[].type` on
  `ferentin_endpoint_destination_rule` is now restricted to the platform's enum
  (`claims`, `context`, `request`, `time`). That column is stored opaquely and
  validated nowhere server-side, so a typo used to survive the write and reach
  the agent, which **drops** a rule whose criteria will not parse — fail-open
  for a `block` rule. The three policy resources are left unvalidated: they go
  through typed DTOs, and their Java DTO enforces only `@NotBlank`, so a
  validator there could reject configs the API accepts today.

### Fixed
- **`client_credentials` auth worked for nobody using the default `auth_url`.**
  The derived default swapped `api.` → `auth.` and stopped there, but the
  platform routes CC token mints **per tenant** and the SDK appends `/token` to
  this value — so the provider posted to the global endpoint and the
  authorization server refused:

  > `invalid_request`: Tenant could not be determined. Use a tenant-specific
  > endpoint for this grant type.

  `auth_url` is consulted *only* on the `client_credentials` path, so its
  default was guaranteed to fail for the one auth mode it exists to serve.
  Anyone following the README with a service-account client hit it on their
  first `terraform plan`; it went unnoticed because token auth
  (`FERENTIN_TOKEN`) skips the mint entirely, and no acceptance test had ever
  been run against a live platform.

  The default now derives `<auth-base>/tenant/<tenant_id>`. Setting `auth_url`
  explicitly still wins, which is how you select the subdomain form
  (`https://<tenant>-sso.auth.<domain>`) — that one cannot be derived, because
  its label is the tenant *slug* and the provider only ever sees the UUID.
  Deriving without a `tenant_id` is now its own diagnostic rather than a
  misleading "endpoint did not contain `api.`".

- **Criteria conditions are sent in the shape the platform actually reads.**
  `ferentin_llm_policy`, `ferentin_mcp_policy`, and
  `ferentin_data_protection_policy` wrapped every condition `value` in a
  `{"value": <actual>}` envelope. Nothing on the platform ever unwrapped it —
  shared-core's `PolicyCriteriaEvaluator` compares `condition.getValue()`
  directly, so `Objects.equals("legal", Map{value=legal})` is `false`.

  **Every criteria-scoped policy this provider wrote silently applied to
  nobody.** For a restrictive policy (deny tools, DLP redaction, limits) scoped
  to a population, that is fail-open: the population it was written to
  constrain was never constrained. In the other direction, a policy whose
  criteria were authored in the admin console could not be read at all — the
  raw value failed SDK decode, so `terraform plan` errored outright.

  Root cause was a generated type, not provider logic: springdoc renders Java
  `Object value` as `{type: object}`, which oapi-codegen turned into
  `*map[string]interface{}` — a Go type that literally cannot hold the string,
  array, or number the field carries. Fixed at the source in
  ferentin-cli-app (`scripts/refresh-openapi.sh` Patch E strips the bogus
  `type` so codegen emits `interface{}`, matching the existing Patch B
  precedent for the same springdoc quirk), then regenerated. The provider now
  sends and reads the value raw, identical to what the admin console writes.

  **Upgrade note — one expected diff per affected condition.** Rows written by
  an older provider still contain the envelope. The first `plan` after
  upgrading shows `{"value":"legal"}` → `"legal"`; applying it repairs the row
  and the policy starts matching. The provider deliberately does **not**
  unwrap legacy envelopes on read: that would make state equal config, produce
  no diff, and leave a policy that matches nobody in place indefinitely. If
  you have criteria-scoped policies, expect that diff and take it.

- **`ferentin_mcp_policy` updates no longer 412 after the first one.** Update
  hardcoded `If-Match: W/"0"` regardless of the row's real version. That is
  correct exactly once — for a freshly-created policy — and a guaranteed 412 for
  every policy that had already been updated, because the platform's
  `McpPolicyService` does enforce the precondition. The version now comes from
  state via a new computed `version` attribute. Found while auditing the same
  pattern for the endpoint-policy resources; platform #2038.

- **`make docs-check` could never pass.** `--rendered-website-dir` is resolved
  relative to the provider directory, so the absolute `mktemp` path made
  `tfplugindocs` write a stray `./var/folders/...` tree into the repo while the
  diff target never existed. Now uses a repo-relative scratch dir and cleans up
  on both success and failure. (The committed docs for
  `data_protection_policy` / `llm_policy` were stale as a result and have been
  regenerated.)

- **`README.md` resource tables were missing shipped resources** —
  `ferentin_data_protection_policy`, `ferentin_mcp_server_from_card`, and the
  four DLP data sources were never added.

- **`managed_by` provenance now reads `"iac"` instead of `"console"`.** The
  SDK transport now stamps `X-Ferentin-Managed-By: iac` and
  `X-Ferentin-Managed-By-Module: terraform-provider-ferentin/<version>` on
  every mutating request (POST/PUT/PATCH/DELETE; reads are skipped — the
  server doesn't persist headers on GETs). Without this, the platform
  fell back to `"console"` and out-of-band edits from the admin console
  didn't surface as drift. Platform #651.

### Added
- **`examples/mcp-server-from-card/`** — drives a `ferentin_mcp_provider` +
  `ferentin_mcp_server` pair from a discovered MCP `server-card.json`
  using `jsondecode(file())`. Shows the kebab-case → underscore mapping
  for transport (the spec's `streamable-http` → the API's `http` /
  `streamable_http`) and `_meta.net.ferentin.transport.auth_type` →
  `upstream_auth_strategy`. Bundles a trimmed copy of the reference
  threat-intel card so `terraform init && terraform validate` works
  out of the box.
- **`ferentin_mcp_server` cc_federated wiring** — four new attributes that
  bind an MCP server to a `ferentin_workload_oauth_client` when
  `upstream_auth_strategy = "cc_federated"`:
  `cc_federated_workload_client_id` (FK), `cc_federated_audience_override`,
  `cc_federated_resource_override`, `cc_federated_scopes_override`. The
  workload client's `default_*` provide the tenant-wide defaults; the
  override fields narrow them per-server. See
  `examples/resources/ferentin_mcp_server/resource.tf` for an
  end-to-end Salesforce example.
- **`ferentin_workload_oauth_client` resource** — outbound OAuth credentials
  used when an `ferentin_mcp_server.upstream_auth_strategy = cc_federated`.
  The platform mints a token at the customer's IdP using these credentials
  and forwards it upstream. WriteOnly secrets (`client_secret`,
  `private_key_jwt_private_key`) with companion `*_wo_version` rotation
  knobs; standard `If-Match` optimistic concurrency. Enum-validated
  `idp_type` (auth0/entra/generic_oidc/okta), `auth_method`
  (client_secret_basic/client_secret_post/private_key_jwt),
  `audience_param_strategy`, and `private_key_jwt_alg`.
- **`ferentin_workload_identity_provider` resource** — inbound trust
  config accepting cloud-issued JWTs (AWS / GCP / Azure / OCI /
  generic_oidc / GitHub) so workloads can authenticate without a
  pre-provisioned client_secret. Enum-validated `cloud_provider` and
  `protocol_type` (OIDC/SAML/WORKLOAD_IDENTITY); server-derived
  discriminator booleans (`aws`, `azure`, `gcp`, etc.) exposed as
  Computed. No `version` field on this entity; Update / Delete are
  last-write-wins.
- **`data "ferentin_workload_oauth_client_test"`** — re-runs the platform's
  IdP-probe action on every plan and exposes `overall_pass`, `error`,
  `error_detail`, `token_type`, `token_endpoint`. Use to gate downstream
  resources on a working IdP binding.
- **`data "ferentin_workload_identity_provider_test"`** — re-runs the
  trust-config probe and returns the platform's raw JSON response (no
  typed shape in the spec). Parse with `jsondecode()`.
- SDK: `pkg/adminapi.WorkloadOAuthClients()` and
  `pkg/adminapi.WorkloadIdentityProviders()` sub-clients exposing CRUD +
  `Test()` (and `VerifyJwks()` on the OAuth client). Tag allowlist in
  `api/oapi-codegen.yaml` expanded to two new tags.

### Changed
- **`endpoint` now defaults to `https://api.ferentin.net`** (production). The
  provider previously errored when no endpoint was configured; it now falls
  back to the production URL after exhausting the attribute / env var /
  shared-profile resolution chain. Local-dev, staging, and air-gapped
  deployments still set `endpoint` explicitly — only the production case
  shortens. Matches the AWS provider's pattern of defaulting to the public
  service URL when nothing more specific is configured.
- **`tenant_id` is now optional and auto-resolves from the JWT's `tid` claim.**
  Every admin-api access token (regardless of grant type — static, CC, or
  shared profile) carries `tid` reflecting the principal's bound tenant; the
  provider decodes the claim and uses it as the default tenant. Set
  `tenant_id` explicitly only to override (e.g. cross-tenant orchestration
  from a single config). The previous "Missing tenant ID" error now appears
  only when both the attribute is unset AND the JWT has no `tid` (which
  usually means an endpoint misconfiguration, not a Ferentin token).

### Added
- **Shared-profile authentication** — third auth path on the provider block,
  alongside `token` and `client_id`/`client_secret`. Reads the tokens that
  `ferentin login --profile <name>` stashes in the OS keyring (or
  `~/.ferentin/profile:<name>` fallback), and transparently refreshes them
  via the stored refresh_token as they expire. Modelled on the AWS provider's
  `profile` + `shared_credentials_files` mechanism.
  - New provider attributes: `profile` (env `FERENTIN_PROFILE`),
    `shared_config_file` (env `FERENTIN_SHARED_CONFIG_FILE`, defaults to
    `~/.ferentin/.ferentin.yaml`).
  - The profile's `endpoint` and `insecure` flag fill in the matching
    provider-block attributes when those are otherwise unset, so a
    `provider "ferentin" { profile = "prod" }` block can be the whole
    configuration.
  - ConfigValidators mutual exclusion: `profile` conflicts with both `token`
    and `client_id`/`client_secret`. Caught at plan time.
  - Backed by a new SDK package `pkg/profileauth` with thread-safe lazy
    refresh, DPoP-aware, persists the rotated token set back to storage so
    parallel processes (CLI + Terraform on the same machine) stay in sync.
- **Cross-attribute ConfigValidators** at plan time:
  - Provider: `token` is `Conflicting` with `client_id` / `client_secret`;
    `client_id` and `client_secret` are `RequiredTogether`. Catches
    mis-shapen auth blocks before any HTTP request.
  - `ferentin_llm_provider_instance`: `aws_region` and `role_arn` are
    `RequiredTogether` (IAM cross-account auth must be specified as a pair).
- **Rich SDK error diagnostics** via `addSDKError` helper. Translates the
  SDK's typed sentinel errors into actionable Terraform diagnostics:
  `ErrPreconditionFailed` → "run terraform refresh", `ErrUnauthorized` →
  "token expired / wrong credentials", `ErrForbidden` → "principal lacks
  scope", `ErrConflict` → "name already taken", `ErrRateLimited` → "rerun
  with -parallelism=1", `ErrServer` → "transient platform error". Replaces
  flat `err.Error()` text on every Create/Read/Update/Delete path.
- **`examples/complete/`** end-to-end composition (8 resources + 2 data
  sources) that the registry can render as a multi-resource walkthrough.
- **Acceptance tests for all 9 resources**: added `mcp_provider`,
  `mcp_policy`, `llm_policy`, `otel_policy`, and `ai_agent` to the existing
  `edge_site`, `llm_provider_instance`, `mcp_server`, `otel_sink` set.
  Total coverage: 9/9. All gated on `TF_ACC=1`.
- **CI/CD scaffolding**:
  - `.github/workflows/ci.yml` — build, lint, unit tests, docs-drift check on
    every PR.
  - `.github/workflows/acceptance.yml` — manually-triggered acceptance run
    against a live platform.
  - `.github/workflows/release.yml` — tag-driven goreleaser release flow
    publishing signed multi-arch binaries.
  - `.goreleaser.yml` — multi-arch (linux/darwin/windows/freebsd ×
    amd64/arm64/arm/386 minus invalid combos) build + GPG-signed checksums.
  - `terraform-registry-manifest.json` — declares protocol v6.
  - `.golangci.yml` — minimal but opinionated lint config (errcheck, govet,
    staticcheck, gocritic, revive, copyloopvar, bodyclose, errorlint).
  - `RELEASE.md` — registry-publishing runbook.
- **OAuth2 client_credentials auth** on the provider block — `client_id` /
  `client_secret` (and optional `auth_url`) opt into automatic token refresh
  via `adminapi.NewWithClientCredentials`. Tokens are minted on first request
  and refreshed ~60s before expiry; suitable for long-running Terraform
  applies and CI jobs where a pre-minted 15-minute token would expire
  mid-flight. Static `token` auth remains supported for tests and ad-hoc
  use.
- **WriteOnly secret attributes** (Terraform 1.11+) on
  `ferentin_llm_provider_instance`: `api_key`, `credentials`, `external_id`.
  Values flow from config to the platform during apply but never enter
  Terraform state — a leaked state file does NOT expose them. Each is paired
  with a companion `<attr>_wo_version` integer; bump it to force the secret
  to be re-sent on the next apply.
- **Explicit defaults via plan modifiers** for boolean attributes (no more
  reliance on opaque server-side defaults). `enabled` defaults to `true` on
  all policy / sink / server / instance / agent resources; edge-site
  `allow_http_upstream` is `false`, `verify_upstream_tls` is `true`,
  `bundle_cloud_mcp` / `llm_enabled` / `mcp_enabled` are `true`,
  `monitoring_enabled` is `false`; `mcp_provider.allow_endpoint_override` is
  `false`; `mcp_policy.validate_arguments` is `true`. Defaults are surfaced
  in the schema docs.
- **Enum validators** on `mcp_server.deployment_mode` /
  `.upstream_auth_strategy` / `.transport_type`,
  `otel_sink.sink_type` / `.protocol` / `.compression`,
  `mcp_provider.transport`, `otel_policy.signals` (per-element), and
  `llm_policy.criteria.operator`. Invalid values are caught at plan time
  with a clear error instead of surfacing as opaque platform 400s during
  apply.
- **`## Import` section** in every resource's schema documentation,
  showing the exact `terraform import` command and the
  `<tenant_id>/<entity_id>` (or `<entity_id>` alone) syntax.

### Changed
- Provider-level `token` and `client_secret` are marked `Sensitive` only
  (not `WriteOnly`). Provider config is never persisted to Terraform state,
  so the resource-level WriteOnly mechanic doesn't apply; Sensitive is the
  correct knob and gives the same practical protection (redacted in logs
  and plan output).
- Auth routing in `Configure()`: setting both `token` and
  `client_id`/`client_secret` now fails with a clear "conflicting auth
  configuration" diagnostic instead of silently preferring one. Setting
  only one half of the client-credentials pair fails with "incomplete
  client_credentials configuration".

### Fixed
- `llm_provider_instance.Update` no longer round-trips the secret
  attributes through state on every plan refresh — secrets are sent only
  when the user bumps the corresponding `*_wo_version` companion, matching
  the documented rotation contract.

[Unreleased]: https://github.com/ferentin-net/terraform-provider-ferentin/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/ferentin-net/terraform-provider-ferentin/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/ferentin-net/terraform-provider-ferentin/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/ferentin-net/terraform-provider-ferentin/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/ferentin-net/terraform-provider-ferentin/releases/tag/v0.1.0
