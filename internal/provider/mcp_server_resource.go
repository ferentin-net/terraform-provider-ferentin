package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// MCPServerResource is the `ferentin_mcp_server` Terraform resource — a
// tenant binding of an MCP provider (catalog entry) to a specific endpoint /
// credential set / routing config. Phase 3 first resource.
//
// The platform's response DTO has ~45 fields; for v0.1 we surface the
// commonly-used subset. Deferred to follow-up versions:
//   - CC federated overrides (`cc_federated_*`)
//   - Per-server provider config / rate-limit / constraint maps
//     (complex nested map<string, map<string, interface{}>> — would require
//     a `dynamic` attribute or per-key schema)
//   - Mint-failure tracking / encryption-key versioning (operational telemetry)
//   - Discovery internals (last_discovered_at, validation_status, etc.)
type MCPServerResource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type MCPServerResourceModel struct {
	// Identity
	ID       types.String `tfsdk:"id"` // composite "<tenant>/<server_uuid>"
	TenantID types.String `tfsdk:"tenant_id"`

	// Required user-supplied
	ProviderID types.String `tfsdk:"provider_id"` // UUID of the parent ferentin_mcp_provider
	Name       types.String `tfsdk:"name"`
	Endpoint   types.String `tfsdk:"endpoint"` // upstream MCP server URL

	// Optional user-supplied
	DisplayName          types.String `tfsdk:"display_name"`
	Description          types.String `tfsdk:"description"`
	Icon                 types.String `tfsdk:"icon"`
	Enabled              types.Bool   `tfsdk:"enabled"`
	Priority             types.Int64  `tfsdk:"priority"`
	HealthCheckURL       types.String `tfsdk:"health_check_url"`
	EdgeSiteID           types.String `tfsdk:"edge_site_id"`
	DeploymentMode       types.String `tfsdk:"deployment_mode"`
	UpstreamAuthStrategy types.String `tfsdk:"upstream_auth_strategy"`
	// Write-only: read from config on Update, never stored in state.
	AcknowledgeSubjectRekey types.Bool   `tfsdk:"acknowledge_subject_rekey"`
	AuthMode                types.String `tfsdk:"auth_mode"`
	TransportType           types.String `tfsdk:"transport_type"`
	EnabledScopes           types.List   `tfsdk:"enabled_scopes"` // []string
	Tags                    types.Map    `tfsdk:"tags"`           // map[string]string
	BearerToken             types.String `tfsdk:"bearer_token"`   // sugar for env = {BEARER_TOKEN: ...}
	Env                     types.Map    `tfsdk:"env"`            // map[string]string — bearer tokens / API keys, encrypted server-side

	// CC-federation overrides — only meaningful when
	// upstream_auth_strategy = "cc_federated". The FK points at a
	// ferentin_workload_oauth_client; the *_override fields narrow that
	// client's `default_*` per-server.
	CcFederatedWorkloadClientID types.String `tfsdk:"cc_federated_workload_client_id"`
	CcFederatedAudienceOverride types.String `tfsdk:"cc_federated_audience_override"`
	CcFederatedResourceOverride types.String `tfsdk:"cc_federated_resource_override"`
	CcFederatedScopesOverride   types.String `tfsdk:"cc_federated_scopes_override"`

	// ID-JAG (EMA) redemption — only meaningful when upstream_auth_strategy is
	// ema_federated or ema_ferentin. The resource client's secret has no field
	// of its own: it travels in `env` as ema_resource_client_secret.
	EmaFederatedIdentityProviderID types.String `tfsdk:"ema_federated_identity_provider_id"`
	EmaResourceClientID            types.String `tfsdk:"ema_resource_client_id"`
	HasResourceClientSecret        types.Bool   `tfsdk:"has_resource_client_secret"`

	// Strategy-neutral scopes requested on a token exchange / mint.
	UpstreamScopesOverride types.String `tfsdk:"upstream_scopes_override"`

	// Keyless Google access (ferentin-platform#3589): only meaningful when
	// upstream_auth_strategy = "google_wif".
	GcpWorkloadIdentityID types.String `tfsdk:"gcp_workload_identity_id"`
	GoogleWifTestRequired types.Bool   `tfsdk:"google_wif_test_required"`

	// Named callers (ferentin-platform#3600), on any shared-credential
	// strategy. Callers is read at create only (the platform writes it into
	// the server's own MCP policy and never returns it), so state keeps the
	// configured value.
	NamedCallersRequired types.Bool `tfsdk:"named_callers_required"`
	Callers              types.List `tfsdk:"callers"`

	// Computed-only: ProviderAuthType is inferred by the platform from the
	// upstream_auth_strategy + provider config; not user-settable through this
	// input DTO. The response exposes it; v0.1 surfaces it as read-only.
	ProviderAuthType types.String `tfsdk:"provider_auth_type"`

	// Computed / server-set
	ServerID              types.String `tfsdk:"server_id"`
	Slug                  types.String `tfsdk:"slug"`
	Version               types.Int64  `tfsdk:"version"`
	AvailableForRouting   types.Bool   `tfsdk:"available_for_routing"`
	Healthy               types.Bool   `tfsdk:"healthy"`
	HealthStatus          types.String `tfsdk:"health_status"`
	CredentialsConfigured types.Bool   `tfsdk:"credentials_configured"`
	ClientFacingURL       types.String `tfsdk:"client_facing_url"`
	CreatedAt             types.String `tfsdk:"created_at"`
	CreatedBy             types.String `tfsdk:"created_by"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
	UpdatedBy             types.String `tfsdk:"updated_by"`
	ManagedBy             types.String `tfsdk:"managed_by"`
	ManagedByClientID     types.String `tfsdk:"managed_by_client_id"`
	ManagedByModule       types.String `tfsdk:"managed_by_module"`
	LastModifiedBy        types.String `tfsdk:"last_modified_by"`
}

func NewMCPServerResource() resource.Resource {
	return &MCPServerResource{}
}

var (
	_ resource.Resource                     = (*MCPServerResource)(nil)
	_ resource.ResourceWithConfigure        = (*MCPServerResource)(nil)
	_ resource.ResourceWithImportState      = (*MCPServerResource)(nil)
	_ resource.ResourceWithConfigValidators = (*MCPServerResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*MCPServerResource)(nil)
)

func (r *MCPServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_server"
}

// ConfigValidators — two plan-time checks:
//
//  1. bearer_token vs env mutual exclusion (they express the same thing
//     two ways; setting both is ambiguous about which BEARER_TOKEN value
//     wins).
//  2. endpoint / deployment_mode / edge_site_id interlock: HTTP, private,
//     and unresolvable endpoints require deployment_mode = edge_routed +
//     an edge_site_id. Otherwise the platform's SSRF guard fails the
//     apply with an opaque 400 that doesn't name the fix.
func (r *MCPServerResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(
			path.MatchRoot("bearer_token"),
			path.MatchRoot("env"),
		),
		mcpServerEndpointValidator{},
		mcpServerGoogleWifValidator{},
		mcpServerNamedCallersValidator{},
	}
}

func (r *MCPServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected ProviderData, got %T", req.ProviderData))
		return
	}
	r.sdk = pd.SDK
	r.tenantID = pd.TenantID
}

func (r *MCPServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A tenant-scoped MCP server — a binding of an MCP provider (catalog entry, see " +
			"`ferentin_mcp_provider`) to a specific endpoint / credential set / routing config. Multiple servers " +
			"per provider are allowed (e.g., per-region, per-env).\n\n" +
			"## Import\n\n" +
			"Existing servers can be imported using `<tenant_id>/<server_id>` " +
			"(or `<server_id>` alone when the provider's default `tenant_id` matches):\n\n" +
			"```\n" +
			"terraform import ferentin_mcp_server.example <tenant_id>/<server_id>\n" +
			"```",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite Terraform resource ID `<tenant_id>/<server_id>`.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Tenant UUID. Defaults to the provider-level value.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"provider_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent MCP provider (from `ferentin_mcp_provider.id` or " +
					"the global catalog). Immutable post-create.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Human-readable name for this server instance (e.g. `salesforce-prod-us`).",
				Required:            true,
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Upstream MCP server URL (e.g. `https://mcp.salesforce.com/sse`).",
				Required:            true,
			},
			"display_name": schema.StringAttribute{
				MarkdownDescription: "Display name shown in the admin console.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Optional description.",
				Optional:            true,
				Computed:            true,
			},
			"icon": schema.StringAttribute{
				MarkdownDescription: "Icon identifier (Lucide / Simple Icons name) for console rendering.",
				Optional:            true,
				Computed:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "When false, the server is registered but skipped by routing. " +
					"Equivalent to the platform's Enable / Disable verbs at runtime. Default `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"priority": schema.Int64Attribute{
				MarkdownDescription: "Routing priority (lower is higher).",
				Optional:            true,
				Computed:            true,
			},
			"health_check_url": schema.StringAttribute{
				MarkdownDescription: "Optional custom health-check URL.",
				Optional:            true,
				Computed:            true,
			},
			"edge_site_id": schema.StringAttribute{
				MarkdownDescription: "Edge site this server is bound to, when applicable. Pull from " +
					"`ferentin_edge_site.us_east.site_id` for edge-routed servers.",
				Optional: true,
				Computed: true,
			},
			"deployment_mode": schema.StringAttribute{
				MarkdownDescription: "Deployment routing mode. Allowed: `public` (cloud-routed), `edge_routed`, " +
					"or null (cloud default).",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("public", "edge_routed"),
				},
			},
			"provider_auth_type": schema.StringAttribute{
				MarkdownDescription: "Computed: authentication type the platform inferred for the provider. " +
					"Not directly user-settable; influenced by `upstream_auth_strategy` and the provider's catalog config.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"acknowledge_subject_rekey": schema.BoolAttribute{
				MarkdownDescription: "Set `true` to proceed with an update that moves this server to a " +
					"different issuer: between `ema_ferentin`, `ema_federated` (or another identity " +
					"provider) and per-user OAuth. The upstream then sees every user under a new subject, " +
					"so the platform refuses such a change with 409 (`signer_change_rekeys_users`) when the " +
					"upstream has seen users through this server in the last 30 days, unless it is " +
					"acknowledged.\n\n" +
					"**WriteOnly** (Terraform 1.11+): sent on the update it is configured for, never stored " +
					"in state, and ignored on create and on any update that does not change the issuer. " +
					"Remove it once the change is applied, so a later issuer change is a deliberate " +
					"decision again.",
				Optional:  true,
				WriteOnly: true,
			},
			"upstream_auth_strategy": schema.StringAttribute{
				MarkdownDescription: "Strategy for authenticating to the upstream MCP server. Allowed: " +
					"`none`, `oauth2_user`, `cc_federated`, `custom_headers`, `static_bearer`, " +
					"`ema_federated`, `ema_ferentin`, `google_wif`.\n\n" +
					"`google_wif` is keyless access to a Google-hosted MCP server from the platform catalog, through " +
					"a `ferentin_gcp_workload_identity`: set `gcp_workload_identity_id` and `callers`. " +
					"It is chosen at create only; an existing server cannot move onto it.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf(
						// Renamed by ferentin-platform#2367, and it was a HARD
						// cutover on the platform side: `xaa_local` and
						// `xaa_federated` are not deprecated aliases, they are
						// refused with a 400. Accepting them here would only move
						// the failure from plan time to apply time, which is the
						// worse of the two — so the old spellings are gone rather
						// than kept alongside. Mirrors the enum in the admin API's
						// snapshot; keep the two in step.
						"none", "oauth2_user", "cc_federated", "custom_headers",
						"static_bearer", "ema_federated", "ema_ferentin", "google_wif",
					),
				},
			},
			"auth_mode": schema.StringAttribute{
				MarkdownDescription: "Whether upstream credentials are agent-bound (`agent` — one tenant-shared " +
					"credential, no per-user binding) or user-bound (`user` — per-user OAuth with per-identity " +
					"credential binding). Resolved at plan time: the provider auto-selects `agent` for " +
					"non-interactive strategies (`static_bearer`, `custom_headers`, `cc_federated`, `google_wif`) to satisfy " +
					"the platform's mig 845 invariant; interactive strategies (`oauth2_user`, `ema_*`) leave " +
					"the value null and let the platform infer. Set explicitly to override. Allowed: `agent`, " +
					"`user`.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					authModeAutoDefaultPlanModifier{},
				},
				Validators: []validator.String{
					stringvalidator.OneOf("agent", "user"),
				},
			},
			"bearer_token": schema.StringAttribute{
				MarkdownDescription: "Bearer token to forward to the upstream MCP when " +
					"`upstream_auth_strategy = \"static_bearer\"`. Sugar for `env = { BEARER_TOKEN = ... }` " +
					"— the common case where the upstream wants a single token in the `Authorization` " +
					"header. Mutually exclusive with `env`. Sensitive — redacted in logs and plan output.",
				Optional:  true,
				Sensitive: true,
			},
			"env": schema.MapAttribute{
				MarkdownDescription: "Plain-text upstream credentials. Values are string-only — these are " +
					"env-var assignments, not arbitrary structured data. Use `bearer_token` instead for the " +
					"common single-token case. For `ema_federated` / `ema_ferentin`, the resource client secret " +
					"paired with `ema_resource_client_id` goes here as `ema_resource_client_secret`. " +
					"Encrypted server-side at rest; sensitive — redacted in logs and plan output.",
				Optional:    true,
				Sensitive:   true,
				ElementType: types.StringType,
			},
			"transport_type": schema.StringAttribute{
				MarkdownDescription: "MCP transport type. Allowed: `sse`, `stdio_tunnel`, `streamable_http`. " +
					"Defaults to the provider catalog entry.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.OneOf("sse", "stdio_tunnel", "streamable_http"),
				},
			},
			"enabled_scopes": schema.ListAttribute{
				MarkdownDescription: "Allowlist of MCP scopes this server is permitted to use. Restricts the " +
					"provider's full scope catalog to what this tenant's policies allow.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Free-form key-value tags for organization and `for_each` filtering.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
			},

			// Client-credentials federation — only set these when
			// upstream_auth_strategy = "cc_federated".
			"cc_federated_workload_client_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the `ferentin_workload_oauth_client` whose credentials the platform " +
					"uses to mint upstream tokens. Required when `upstream_auth_strategy = cc_federated`; " +
					"ignored otherwise.",
				Optional: true,
				Computed: true,
			},
			"cc_federated_audience_override": schema.StringAttribute{
				MarkdownDescription: "Per-server `audience` value sent at mint time. Narrows the workload OAuth " +
					"client's `default_audience` for just this server. Only meaningful with `cc_federated`.",
				Optional: true,
				Computed: true,
			},
			"cc_federated_resource_override": schema.StringAttribute{
				MarkdownDescription: "Per-server RFC 8707 `resource` value. Narrows the workload OAuth client's " +
					"`default_resource` for just this server. Only meaningful with `cc_federated`.",
				Optional: true,
				Computed: true,
			},
			"cc_federated_scopes_override": schema.StringAttribute{
				MarkdownDescription: "Per-server space-delimited scopes. Narrows the workload OAuth client's " +
					"`default_scopes` for just this server. Only meaningful with `cc_federated`.",
				Optional: true,
				Computed: true,
			},

			// ID-JAG (EMA) redemption — only set these when
			// upstream_auth_strategy is ema_federated or ema_ferentin; the
			// platform refuses them on any other strategy.
			"ema_federated_identity_provider_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the tenant OIDC identity provider whose per-user identity assertion " +
					"backs the ID-JAG exchange. Required when `upstream_auth_strategy = ema_federated`; " +
					"refused otherwise.",
				Optional: true,
				Computed: true,
			},
			"ema_resource_client_id": schema.StringAttribute{
				MarkdownDescription: "Client id presented at the upstream **resource** authorization server when " +
					"redeeming an ID-JAG (`ema_federated` / `ema_ferentin` only). Distinct from the IdP client id: " +
					"the resource AS issues the redeeming client its own registration. Its secret goes in `env` " +
					"as `ema_resource_client_secret` and is never returned; see `has_resource_client_secret`. " +
					"Leave unset only for a public or CIMD client.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(255),
				},
			},
			"has_resource_client_secret": schema.BoolAttribute{
				MarkdownDescription: "Whether a resource client secret (`ema_resource_client_secret`) is stored. " +
					"Presence only — the secret is never returned. Null for a non-EMA server.",
				Computed: true,
			},
			"upstream_scopes_override": schema.StringAttribute{
				MarkdownDescription: "Space-delimited scopes requested from the upstream on a token exchange / mint. " +
					"Applies to any strategy. For `ema_federated` / `ema_ferentin` this is the resource scope set " +
					"the ID-JAG is minted for (e.g. `todos.read mcp.access`) and must be configured: it is not " +
					"discoverable from the upstream.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(2048),
				},
			},

			// Keyless Google access — only set these when
			// upstream_auth_strategy = "google_wif".
			"gcp_workload_identity_id": schema.StringAttribute{
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidPattern, "must be a lower-case UUID, as identity_id gives it"),
				},
				MarkdownDescription: "The `ferentin_gcp_workload_identity` (its `identity_id`) the server mints Google " +
					"tokens through. Required when `upstream_auth_strategy = \"google_wif\"`; refused otherwise. The " +
					"identity must list this server's catalog provider in `allowed_provider_ids`, and its mode must be " +
					"one the catalog card offers. Attaching or switching the identity pauses the server until " +
					"`data.ferentin_mcp_server_google_wif_test` passes.",
				Optional: true,
				Computed: true,
			},
			"named_callers_required": schema.BoolAttribute{
				MarkdownDescription: "Only named service accounts may call this server (ferentin-platform#3600). Its " +
					"upstream credential is shared by every caller, so the upstream cannot tell callers apart and the " +
					"MCP policy is the only per-caller control. When true, every enabled policy granting the server must " +
					"name its callers (`client_id` equals or in), and every call must come from one of them with a " +
					"client-credentials token; a person's session and a platform system client are refused.\n\n" +
					"Valid only with `upstream_auth_strategy` `google_wif`, `cc_federated`, `static_bearer` or " +
					"`custom_headers`, and never on an edge-routed server. Defaults to true for `google_wif` and false " +
					"otherwise. A `google_wif` server whose identity is in `domain_delegation` mode cannot turn it off.\n\n" +
					"On create, true needs `callers`. On an existing server, turning it on is refused while any enabled, " +
					"enforcing policy that grants the server (deny and `report_only` ones do not) does not name its " +
					"callers, so apply the policy change first: a `ferentin_mcp_policy` that grants the server depends " +
					"on it and is applied after it. Turning it off needs `policy:rw`, and is required before moving a " +
					"restricted server to a per-user strategy or to edge routing.\n\n" +
					"Left unset, it is planned true for a `google_wif` server and whenever `callers` is set, so a " +
					"server turned off outside Terraform shows a diff. Otherwise unset keeps what the server has.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"callers": schema.ListAttribute{
				MarkdownDescription: "The client ids of the service accounts this server admits, for example " +
					"`ferentin_ai_agent.<name>.client_id` of an agent with `grant_types = [\"client_credentials\"]`. " +
					"Required on create when `named_callers_required` is true (the `google_wif` default), and refused " +
					"when it is false. Each must be an active client of the tenant whose only grant is " +
					"`client_credentials`, so no person's session reaches the shared credential. At most 20.\n\n" +
					"**Read at create only.** The platform writes the callers into an MCP policy of the server's own, " +
					"named `Named callers: <name> (<id prefix>)`. For `google_wif` that policy grants only the read " +
					"tools the catalog card names. To change who may call the server later, edit that policy; changing " +
					"this list on an existing server is refused at plan. The create needs `policy:rw` as well as " +
					"`mcp:servers:rw`.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.SizeBetween(1, 20),
					listvalidator.UniqueValues(),
					listvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 255)),
				},
			},
			"google_wif_test_required": schema.BoolAttribute{
				MarkdownDescription: "For a `google_wif` server: true while the server is paused until its own Google " +
					"test passes (`data.ferentin_mcp_server_google_wif_test`). A privileged change to the identity " +
					"also pauses it; see the identity's `test_required`. Null for every other strategy.",
				Computed: true,
			},

			// Computed
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Server-generated UUID.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "Server-derived URL slug.",
				Computed:            true,
			},
			"version": schema.Int64Attribute{
				MarkdownDescription: "Optimistic-concurrency version (platform #649) for If-Match.",
				Computed:            true,
			},
			"available_for_routing": schema.BoolAttribute{
				MarkdownDescription: "Whether this server is eligible for routing right now (combines `enabled`, " +
					"health, and credentials-configured).",
				Computed: true,
			},
			"healthy": schema.BoolAttribute{
				MarkdownDescription: "Boolean health from the most recent check.",
				Computed:            true,
			},
			"health_status": schema.StringAttribute{
				MarkdownDescription: "Detailed health status string.",
				Computed:            true,
			},
			"credentials_configured": schema.BoolAttribute{
				MarkdownDescription: "True when the server has usable credentials configured (e.g., OAuth2 " +
					"registration completed or shared bearer set).",
				Computed: true,
			},
			"client_facing_url": schema.StringAttribute{
				MarkdownDescription: "URL clients connect to (often distinct from `endpoint` — the platform " +
					"fronts the upstream server).",
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 timestamp of creation.",
				Computed:            true,
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Principal that created the server.",
				Computed:            true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 timestamp of most recent update.",
				Computed:            true,
			},
			"updated_by": schema.StringAttribute{
				MarkdownDescription: "Principal that performed the most recent update.",
				Computed:            true,
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "Provenance label of the original creator (platform #651). Immutable.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by_client_id": schema.StringAttribute{
				MarkdownDescription: "OAuth2 client_id of the original creator.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"managed_by_module": schema.StringAttribute{
				MarkdownDescription: "Module label from `X-Ferentin-Managed-By-Module`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_modified_by": schema.StringAttribute{
				MarkdownDescription: "Provenance of the most recent writer; drift signal when ≠ `managed_by`.",
				Computed:            true,
			},
		},
	}
}

func (r *MCPServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(plan.TenantID)
	body, err := plan.toCreateBody(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid MCP server config", err.Error())
		return
	}

	srv, err := r.sdk.MCPServers().Create(ctx, tenantID, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to create MCP server", err)
		return
	}

	state := mcpServerToModel(tenantID, srv)
	// auth_mode now arrives from the wire (post platform#856). env and
	// bearer_token are write-only and never echoed — carry the planned
	// values forward so TF doesn't report "inconsistent result after apply".
	state.BearerToken = plan.BearerToken
	state.Env = plan.Env
	state.Callers = plan.Callers
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *MCPServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MCPServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	serverID := state.ServerID.ValueString()

	srv, err := r.sdk.MCPServers().Get(ctx, tenantID, serverID)
	if err != nil {
		if errors.Is(err, adminapi.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		addSDKError(&resp.Diagnostics, "Failed to read MCP server", err)
		return
	}

	refreshed := mcpServerToModel(tenantID, srv)
	// env / bearer_token are write-only and never echoed — preserve prior
	// state so they don't drift to null on every refresh. auth_mode
	// arrives from the wire post platform#856 and the mapper populates it.
	refreshed.BearerToken = state.BearerToken
	refreshed.Env = state.Env
	refreshed.Callers = state.Callers
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	serverID := state.ServerID.ValueString()
	version := strconv.FormatInt(state.Version.ValueInt64(), 10)

	body, err := plan.toUpdateBody(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid MCP server config", err.Error())
		return
	}
	omitUnchangedGoogleWifFields(&body, state, plan)
	// Sent only when it changes: the platform reads its absence as "leave it",
	// and turning it off needs policy:rw, which an unrelated edit must not.
	if !plan.NamedCallersRequired.IsNull() && !plan.NamedCallersRequired.IsUnknown() &&
		!plan.NamedCallersRequired.Equal(state.NamedCallersRequired) {
		v := plan.NamedCallersRequired.ValueBool()
		body.NamedCallersRequired = &v
	}
	// Write-only, so the plan holds null: read it from config.
	var ack types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("acknowledge_subject_rekey"), &ack)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !ack.IsNull() && !ack.IsUnknown() && ack.ValueBool() {
		t := true
		body.AcknowledgeSubjectRekey = &t
	}

	srv, err := r.sdk.MCPServers().Update(ctx, tenantID, serverID, version, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to update MCP server", err)
		return
	}

	refreshed := mcpServerToModel(tenantID, srv)
	// bearer_token + env carry-forward — see Create handler. auth_mode
	// flows from the wire post platform#856.
	refreshed.BearerToken = plan.BearerToken
	refreshed.Env = plan.Env
	refreshed.Callers = plan.Callers
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MCPServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	serverID := state.ServerID.ValueString()
	version := strconv.FormatInt(state.Version.ValueInt64(), 10)

	err := r.sdk.MCPServers().Delete(ctx, tenantID, serverID, version)
	if err != nil {
		if errors.Is(err, adminapi.ErrNotFound) {
			return
		}
		addSDKError(&resp.Diagnostics, "Failed to delete MCP server", err)
	}
}

func (r *MCPServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	var tenantID, serverID string
	switch len(parts) {
	case 1:
		tenantID = r.tenantID
		serverID = parts[0]
	case 2:
		tenantID = parts[0]
		serverID = parts[1]
	}
	if tenantID == "" {
		resp.Diagnostics.AddError(
			"Cannot determine tenant for import",
			"Pass `<tenant_id>/<server_id>` or configure `tenant_id` on the provider block.",
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenantID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_id"), serverID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tenantID+"/"+serverID)...)
}

func (r *MCPServerResource) resolveTenant(perResource types.String) string {
	if !perResource.IsNull() && !perResource.IsUnknown() && perResource.ValueString() != "" {
		return perResource.ValueString()
	}
	return r.tenantID
}

// Below: model ↔ SDK conversion.
//
// Post-ferentin-platform#838: McpServerCreateRequest and McpServerUpdateRequest
// are now distinct types — Create has Name + ProviderId required, Update is a
// sparse all-pointer patch. Create and Update body builders are separate
// to reflect that.

func (m *MCPServerResourceModel) toCreateBody(ctx context.Context) (adminapi.MCPServerCreate, error) {
	body := adminapi.MCPServerCreate{
		Name: m.Name.ValueString(),
	}
	if !m.ProviderID.IsNull() && !m.ProviderID.IsUnknown() {
		pid, err := uuid.Parse(m.ProviderID.ValueString())
		if err != nil {
			return body, fmt.Errorf("provider_id %q is not a UUID: %w", m.ProviderID.ValueString(), err)
		}
		body.ProviderId = openapi_types.UUID(pid)
	}
	setStringPtr(m.DisplayName, &body.DisplayName)
	setStringPtr(m.Description, &body.Description)
	setStringPtr(m.Icon, &body.Icon)
	setStringPtr(m.Endpoint, &body.Endpoint)
	setStringPtr(m.HealthCheckURL, &body.HealthCheckUrl)
	setStringPtr(m.EdgeSiteID, &body.EdgeSiteId)
	setBoolPtr(m.Enabled, &body.Enabled)
	setInt32Ptr(m.Priority, &body.Priority)
	if !m.TransportType.IsNull() && !m.TransportType.IsUnknown() {
		v := gen.McpServerCreateRequestTransportType(m.TransportType.ValueString())
		body.TransportType = &v
	}
	if !m.UpstreamAuthStrategy.IsNull() && !m.UpstreamAuthStrategy.IsUnknown() {
		v := gen.McpServerCreateRequestUpstreamAuthStrategy(m.UpstreamAuthStrategy.ValueString())
		body.UpstreamAuthStrategy = &v
	}
	// auth_mode/strategy interlock (ferentin-platform mig 845): a
	// non-interactive strategy must pair with `agent`, never `user`. Take
	// the user's value if set; otherwise auto-pick `agent` for the three
	// non-interactive strategies so the demo doesn't need to know about
	// the invariant.
	if !m.AuthMode.IsNull() && !m.AuthMode.IsUnknown() {
		v := gen.McpServerCreateRequestAuthMode(m.AuthMode.ValueString())
		body.AuthMode = &v
	} else if !m.UpstreamAuthStrategy.IsNull() && !m.UpstreamAuthStrategy.IsUnknown() {
		switch m.UpstreamAuthStrategy.ValueString() {
		case "static_bearer", "custom_headers", "cc_federated", "google_wif":
			v := gen.McpServerCreateRequestAuthModeAgent
			body.AuthMode = &v
		}
	}
	if env := resolveEnv(ctx, m.BearerToken, m.Env); env != nil {
		body.Env = env
	}
	if !m.DeploymentMode.IsNull() && !m.DeploymentMode.IsUnknown() {
		v := gen.McpServerCreateRequestDeploymentMode(m.DeploymentMode.ValueString())
		body.DeploymentMode = &v
	}
	if !m.EnabledScopes.IsNull() && !m.EnabledScopes.IsUnknown() {
		var scopes []string
		_ = m.EnabledScopes.ElementsAs(ctx, &scopes, false)
		body.EnabledScopes = &scopes
	}
	if !m.Tags.IsNull() && !m.Tags.IsUnknown() {
		var tags map[string]string
		_ = m.Tags.ElementsAs(ctx, &tags, false)
		body.Tags = &tags
	}
	if !m.CcFederatedWorkloadClientID.IsNull() && !m.CcFederatedWorkloadClientID.IsUnknown() && m.CcFederatedWorkloadClientID.ValueString() != "" {
		id, err := uuid.Parse(m.CcFederatedWorkloadClientID.ValueString())
		if err != nil {
			return body, fmt.Errorf("cc_federated_workload_client_id %q is not a UUID: %w", m.CcFederatedWorkloadClientID.ValueString(), err)
		}
		u := openapi_types.UUID(id)
		body.CcFederatedWorkloadClientId = &u
	}
	setStringPtr(m.CcFederatedAudienceOverride, &body.CcFederatedAudienceOverride)
	setStringPtr(m.CcFederatedResourceOverride, &body.CcFederatedResourceOverride)
	setStringPtr(m.CcFederatedScopesOverride, &body.CcFederatedScopesOverride)
	idp, err := m.emaFederatedIdentityProviderID()
	if err != nil {
		return body, err
	}
	body.EmaFederatedIdentityProviderId = idp
	setStringPtr(m.EmaResourceClientID, &body.EmaResourceClientId)
	setStringPtr(m.UpstreamScopesOverride, &body.UpstreamScopesOverride)
	gcp, err := m.gcpWorkloadIdentityID()
	if err != nil {
		return body, err
	}
	body.GcpWorkloadIdentityId = gcp
	setBoolPtr(m.NamedCallersRequired, &body.NamedCallersRequired)
	if !m.Callers.IsNull() && !m.Callers.IsUnknown() {
		callers := stringListToSDK(ctx, m.Callers)
		body.Callers = &callers
	}
	return body, nil
}

func (m *MCPServerResourceModel) toUpdateBody(ctx context.Context) (adminapi.MCPServerUpdate, error) {
	body := adminapi.MCPServerUpdate{}
	setStringPtr(m.Name, &body.Name)
	setStringPtr(m.DisplayName, &body.DisplayName)
	setStringPtr(m.Description, &body.Description)
	setStringPtr(m.Icon, &body.Icon)
	setStringPtr(m.Endpoint, &body.Endpoint)
	setStringPtr(m.HealthCheckURL, &body.HealthCheckUrl)
	setStringPtr(m.EdgeSiteID, &body.EdgeSiteId)
	setBoolPtr(m.Enabled, &body.Enabled)
	setInt32Ptr(m.Priority, &body.Priority)
	if !m.TransportType.IsNull() && !m.TransportType.IsUnknown() {
		v := gen.McpServerUpdateRequestTransportType(m.TransportType.ValueString())
		body.TransportType = &v
	}
	if !m.UpstreamAuthStrategy.IsNull() && !m.UpstreamAuthStrategy.IsUnknown() {
		v := gen.McpServerUpdateRequestUpstreamAuthStrategy(m.UpstreamAuthStrategy.ValueString())
		body.UpstreamAuthStrategy = &v
	}
	if !m.AuthMode.IsNull() && !m.AuthMode.IsUnknown() {
		v := gen.McpServerUpdateRequestAuthMode(m.AuthMode.ValueString())
		body.AuthMode = &v
	} else if !m.UpstreamAuthStrategy.IsNull() && !m.UpstreamAuthStrategy.IsUnknown() {
		// Mirror toCreateBody — same auth_mode/strategy interlock.
		switch m.UpstreamAuthStrategy.ValueString() {
		case "static_bearer", "custom_headers", "cc_federated", "google_wif":
			v := gen.McpServerUpdateRequestAuthModeAgent
			body.AuthMode = &v
		}
	}
	if env := resolveEnv(ctx, m.BearerToken, m.Env); env != nil {
		body.Env = env
	}
	if !m.DeploymentMode.IsNull() && !m.DeploymentMode.IsUnknown() {
		v := gen.McpServerUpdateRequestDeploymentMode(m.DeploymentMode.ValueString())
		body.DeploymentMode = &v
	}
	if !m.EnabledScopes.IsNull() && !m.EnabledScopes.IsUnknown() {
		var scopes []string
		_ = m.EnabledScopes.ElementsAs(ctx, &scopes, false)
		body.EnabledScopes = &scopes
	}
	if !m.Tags.IsNull() && !m.Tags.IsUnknown() {
		var tags map[string]string
		_ = m.Tags.ElementsAs(ctx, &tags, false)
		body.Tags = &tags
	}
	if !m.CcFederatedWorkloadClientID.IsNull() && !m.CcFederatedWorkloadClientID.IsUnknown() && m.CcFederatedWorkloadClientID.ValueString() != "" {
		id, err := uuid.Parse(m.CcFederatedWorkloadClientID.ValueString())
		if err != nil {
			return body, fmt.Errorf("cc_federated_workload_client_id %q is not a UUID: %w", m.CcFederatedWorkloadClientID.ValueString(), err)
		}
		u := openapi_types.UUID(id)
		body.CcFederatedWorkloadClientId = &u
	}
	setStringPtr(m.CcFederatedAudienceOverride, &body.CcFederatedAudienceOverride)
	setStringPtr(m.CcFederatedResourceOverride, &body.CcFederatedResourceOverride)
	setStringPtr(m.CcFederatedScopesOverride, &body.CcFederatedScopesOverride)
	idp, err := m.emaFederatedIdentityProviderID()
	if err != nil {
		return body, err
	}
	body.EmaFederatedIdentityProviderId = idp
	setStringPtr(m.EmaResourceClientID, &body.EmaResourceClientId)
	setStringPtr(m.UpstreamScopesOverride, &body.UpstreamScopesOverride)
	gcp, err := m.gcpWorkloadIdentityID()
	if err != nil {
		return body, err
	}
	body.GcpWorkloadIdentityId = gcp
	return body, nil
}

// gcpWorkloadIdentityID parses the optional Google identity FK; nil when unset.
func (m *MCPServerResourceModel) gcpWorkloadIdentityID() (*openapi_types.UUID, error) {
	v := m.GcpWorkloadIdentityID
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		return nil, fmt.Errorf("gcp_workload_identity_id %q is not a UUID: %w", v.ValueString(), err)
	}
	u := openapi_types.UUID(id)
	return &u, nil
}

// emaFederatedIdentityProviderID parses the optional EMA identity-provider FK;
// nil when unset.
func (m *MCPServerResourceModel) emaFederatedIdentityProviderID() (*openapi_types.UUID, error) {
	v := m.EmaFederatedIdentityProviderID
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v.ValueString())
	if err != nil {
		return nil, fmt.Errorf("ema_federated_identity_provider_id %q is not a UUID: %w", v.ValueString(), err)
	}
	u := openapi_types.UUID(id)
	return &u, nil
}

// mcpServerToModel maps the SDK response (gen.McpServerResponseDto) into
// Terraform state.
func mcpServerToModel(tenantID string, srv *adminapi.MCPServer) MCPServerResourceModel {
	m := MCPServerResourceModel{
		TenantID: types.StringValue(tenantID),
	}
	if srv.Id != nil {
		m.ServerID = types.StringValue(srv.Id.String())
	} else {
		m.ServerID = types.StringNull()
	}
	m.ID = types.StringValue(tenantID + "/" + m.ServerID.ValueString())

	if srv.ProviderId != nil {
		m.ProviderID = types.StringValue(srv.ProviderId.String())
	} else {
		m.ProviderID = types.StringNull()
	}

	m.Version = int64PtrToTF(srv.Version)
	m.Name = strPtrToTF(srv.Name)
	m.Endpoint = strPtrToTF(srv.Endpoint)
	m.DisplayName = strPtrToTF(srv.DisplayName)
	m.Description = strPtrToTF(srv.Description)
	m.Icon = strPtrToTF(srv.Icon)
	m.Enabled = boolPtrOrDefault(srv.Enabled)
	m.Priority = int32PtrToTF(srv.Priority)
	m.HealthCheckURL = strPtrToTF(srv.HealthCheckUrl)
	m.EdgeSiteID = strPtrToTF(srv.EdgeSiteId)
	m.DeploymentMode = enumPtrToTF(srv.DeploymentMode)
	m.ProviderAuthType = enumPtrToTF(srv.ProviderAuthType)
	m.UpstreamAuthStrategy = enumPtrToTF(srv.UpstreamAuthStrategy)
	m.AuthMode = enumPtrToTF(srv.AuthMode)
	m.TransportType = strPtrToTF(srv.TransportType)
	// env is write-only on the wire (encrypted at rest, never echoed) —
	// callers must carry the plan / prior-state value forward in their
	// handlers; mapper leaves it untouched here.

	m.Slug = strPtrToTF(srv.Slug)
	m.AvailableForRouting = boolPtrOrDefault(srv.AvailableForRouting)
	m.Healthy = boolPtrOrDefault(srv.Healthy)
	m.HealthStatus = strPtrToTF(srv.HealthStatus)
	m.CredentialsConfigured = boolPtrOrDefault(srv.CredentialsConfigured)
	m.ClientFacingURL = strPtrToTF(srv.ClientFacingUrl)
	m.CreatedAt = timePtrToTF(srv.CreatedAt)
	m.CreatedBy = strPtrToTF(srv.CreatedBy)
	m.UpdatedAt = timePtrToTF(srv.UpdatedAt)
	m.UpdatedBy = strPtrToTF(srv.UpdatedBy)
	m.ManagedBy = enumPtrToTF(srv.ManagedBy)
	m.ManagedByClientID = strPtrToTF(srv.ManagedByClientId)
	m.ManagedByModule = strPtrToTF(srv.ManagedByModule)
	m.LastModifiedBy = enumPtrToTF(srv.LastModifiedBy)

	// enabled_scopes
	if srv.EnabledScopes != nil {
		elems := make([]attr.Value, 0, len(*srv.EnabledScopes))
		for _, s := range *srv.EnabledScopes {
			elems = append(elems, types.StringValue(s))
		}
		lv, _ := types.ListValue(types.StringType, elems)
		m.EnabledScopes = lv
	} else {
		m.EnabledScopes = types.ListNull(types.StringType)
	}

	// tags
	if srv.Tags != nil {
		elems := make(map[string]attr.Value, len(*srv.Tags))
		for k, v := range *srv.Tags {
			elems[k] = types.StringValue(v)
		}
		mv, _ := types.MapValue(types.StringType, elems)
		m.Tags = mv
	} else {
		m.Tags = types.MapNull(types.StringType)
	}

	// cc_federated_* fields. The FK is only populated when the platform's
	// upstream_auth_strategy is cc_federated; otherwise these read as null.
	if srv.CcFederatedWorkloadClientId != nil {
		m.CcFederatedWorkloadClientID = types.StringValue(srv.CcFederatedWorkloadClientId.String())
	} else {
		m.CcFederatedWorkloadClientID = types.StringNull()
	}
	m.CcFederatedAudienceOverride = strPtrToTF(srv.CcFederatedAudienceOverride)
	m.CcFederatedResourceOverride = strPtrToTF(srv.CcFederatedResourceOverride)
	m.CcFederatedScopesOverride = strPtrToTF(srv.CcFederatedScopesOverride)

	if srv.EmaFederatedIdentityProviderId != nil {
		m.EmaFederatedIdentityProviderID = types.StringValue(srv.EmaFederatedIdentityProviderId.String())
	} else {
		m.EmaFederatedIdentityProviderID = types.StringNull()
	}
	m.EmaResourceClientID = strPtrToTF(srv.EmaResourceClientId)
	m.HasResourceClientSecret = boolPtrOrDefault(srv.HasResourceClientSecret)
	m.UpstreamScopesOverride = strPtrToTF(srv.UpstreamScopesOverride)

	if srv.GcpWorkloadIdentityId != nil {
		m.GcpWorkloadIdentityID = types.StringValue(srv.GcpWorkloadIdentityId.String())
	} else {
		m.GcpWorkloadIdentityID = types.StringNull()
	}
	m.GoogleWifTestRequired = boolPtrOrDefault(srv.GoogleWifTestRequired)
	m.NamedCallersRequired = boolPtrOrDefault(srv.NamedCallersRequired)
	// callers is never returned; the handlers carry it forward.
	m.Callers = types.ListNull(types.StringType)

	return m
}

// Suppress unused imports warning for openapi_types — only needed by callers
// that build a UUID directly. Keep present for future use.
var _ = openapi_types.UUID{}
