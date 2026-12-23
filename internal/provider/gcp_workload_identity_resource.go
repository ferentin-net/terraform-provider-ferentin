package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// GCPWorkloadIdentityResource is the `ferentin_gcp_workload_identity`
// Terraform resource: a keyless Google identity (ferentin-platform#3589). An
// MCP server with `upstream_auth_strategy = "google_wif"` mints Google access
// tokens through it, by Workload Identity Federation against the tenant's own
// Ferentin issuer. No Google secret exists anywhere.
//
// Privileged changes pause every server using the identity until the
// identity's test passes again, so the resource refuses one at plan time
// unless `confirm_privileged_change` is set, and names the servers it pauses.
// Every update sends If-Match with the version in state, so a confirmation is
// tied to the identity the plan was made against.
type GCPWorkloadIdentityResource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type GCPWorkloadIdentityResourceModel struct {
	ID         types.String `tfsdk:"id"` // composite "<tenant>/<identity_uuid>"
	TenantID   types.String `tfsdk:"tenant_id"`
	IdentityID types.String `tfsdk:"identity_id"`

	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	WifProvider         types.String `tfsdk:"wif_provider"`
	JwtAudienceOverride types.String `tfsdk:"jwt_audience_override"`
	ServiceAccountEmail types.String `tfsdk:"service_account_email"`
	Mode                types.String `tfsdk:"mode"`
	DwdSubject          types.String `tfsdk:"dwd_subject"`
	ScopeCeiling        types.Set    `tfsdk:"scope_ceiling"`
	AllowedProviderIDs  types.Set    `tfsdk:"allowed_provider_ids"`
	Status              types.String `tfsdk:"status"`

	AllowedLLMProviderTypes types.Set `tfsdk:"allowed_llm_provider_types"`

	// Write-only: read from config on update, never stored in state.
	ConfirmPrivilegedChange types.Bool `tfsdk:"confirm_privileged_change"`

	Version       types.Int64  `tfsdk:"version"`
	ConfigVersion types.Int64  `tfsdk:"config_version"`
	TestedVersion types.Int64  `tfsdk:"tested_version"`
	TestRequired  types.Bool   `tfsdk:"test_required"`
	LastTestAt    types.String `tfsdk:"last_test_at"`
	Setup         types.Object `tfsdk:"setup"`

	CreatedAt         types.String `tfsdk:"created_at"`
	CreatedBy         types.String `tfsdk:"created_by"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
	UpdatedBy         types.String `tfsdk:"updated_by"`
	ManagedBy         types.String `tfsdk:"managed_by"`
	ManagedByClientID types.String `tfsdk:"managed_by_client_id"`
	ManagedByModule   types.String `tfsdk:"managed_by_module"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
}

// gcpIdentitySetupAttrTypes is the shape of the computed `setup` object: the
// values the customer's Google Cloud configuration must name.
var gcpIdentitySetupAttrTypes = map[string]attr.Type{
	"issuer":              types.StringType,
	"jwks_uri":            types.StringType,
	"subject":             types.StringType,
	"audience":            types.StringType,
	"principal":           types.StringType,
	"attribute_condition": types.StringType,
	"grant":               types.StringType,
}

const (
	gcpModeServiceAccount   = "service_account"
	gcpModeDomainDelegation = "domain_delegation"

	// The scope Vertex AI tokens need in the identity's ceiling.
	gcpCloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"
)

// The platform's own rules (shared-core GoogleWifIssuer, admin-api
// GoogleWifTokenChain.SCOPE), checked at plan time so a typo is not an apply
// failure. The platform checks again.
var (
	gcpWifProviderPattern    = regexp.MustCompile(`^//iam\.googleapis\.com/projects/\d{1,20}/locations/global/workloadIdentityPools/[a-z0-9-]{4,32}/providers/[a-z0-9-]{4,32}$`)
	gcpServiceAccountPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]@[a-z][a-z0-9-]{4,28}[a-z0-9]\.iam\.gserviceaccount\.com$`)
	gcpScopePattern          = regexp.MustCompile(`^https://www\.googleapis\.com/auth/[a-z][a-z0-9._-]{0,99}$`)
	// Lower case only: the platform returns UUIDs in lower case, so an
	// upper-case value would read back different from the plan.
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	// The platform trims these values, so surrounding whitespace would read
	// back different from the plan.
	noSurroundingSpace = regexp.MustCompile(`(?s)^\S(.*\S)?$`)
)

const noSurroundingSpaceMsg = "must not be empty or start or end with whitespace"

func NewGCPWorkloadIdentityResource() resource.Resource {
	return &GCPWorkloadIdentityResource{}
}

var (
	_ resource.Resource                   = (*GCPWorkloadIdentityResource)(nil)
	_ resource.ResourceWithConfigure      = (*GCPWorkloadIdentityResource)(nil)
	_ resource.ResourceWithImportState    = (*GCPWorkloadIdentityResource)(nil)
	_ resource.ResourceWithValidateConfig = (*GCPWorkloadIdentityResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*GCPWorkloadIdentityResource)(nil)
)

func (r *GCPWorkloadIdentityResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gcp_workload_identity"
}

func (r *GCPWorkloadIdentityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *GCPWorkloadIdentityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A keyless Google identity. An `ferentin_mcp_server` with " +
			"`upstream_auth_strategy = \"google_wif\"` mints Google access tokens through it, by Workload " +
			"Identity Federation: Ferentin signs a short-lived assertion as the tenant's own issuer, Google's STS " +
			"exchanges it, and IAM Credentials impersonates the service account. No Google key or secret is " +
			"stored anywhere. A Vertex AI `ferentin_llm_provider` with `auth_type = \"workload_identity\"` uses " +
			"one the same way.\n\n" +
			"The computed `setup` object holds what your Google Cloud configuration must name: the issuer for the " +
			"workload identity pool provider, its attribute condition, and the principal to grant on the service " +
			"account. See the [keyless Google Drive guide](../guides/google-drive-keyless.md).\n\n" +
			"**Privileged changes.** Changing `wif_provider`, `jwt_audience_override`, `service_account_email`, " +
			"`mode` or `dwd_subject`, adding a scope to `scope_ceiling`, or adding to `allowed_provider_ids` " +
			"or `allowed_llm_provider_types` pauses every MCP server and LLM provider using the identity until " +
			"the identity's test passes again. The plan refuses such a change, naming what it pauses, until you set " +
			"`confirm_privileged_change = true`. Narrowing the ceiling or either list applies at once.\n\n" +
			"**Destroy** is refused while an MCP server or LLM provider uses the identity.\n\n" +
			"Needs `idps:rw`. Requires a platform with keyless Google identities enabled; on any other, every " +
			"call answers 404.\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_gcp_workload_identity.example <tenant_id>/<identity_id>\n" +
			"```",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite Terraform resource ID `<tenant_id>/<identity_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Tenant UUID. Defaults to the provider-level `tenant_id`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"identity_id": schema.StringAttribute{
				MarkdownDescription: "Server-generated UUID of the identity. This is what " +
					"`gcp_workload_identity_id` takes on `ferentin_mcp_server` and `ferentin_llm_provider`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name, unique in the tenant.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 200),
					stringvalidator.RegexMatches(noSurroundingSpace, noSurroundingSpaceMsg),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Optional description. Removing it clears it.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(1000),
					stringvalidator.RegexMatches(noSurroundingSpace, noSurroundingSpaceMsg),
				},
			},
			"wif_provider": schema.StringAttribute{
				MarkdownDescription: "Full resource name of the workload identity pool provider that trusts this " +
					"identity, with the project **number**: " +
					"`//iam.googleapis.com/projects/<number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>`. " +
					"Privileged.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(300),
					stringvalidator.RegexMatches(gcpWifProviderPattern,
						"must be //iam.googleapis.com/projects/<project number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>"),
				},
			},
			"jwt_audience_override": schema.StringAttribute{
				MarkdownDescription: "Overrides the assertion audience derived from `wif_provider`. Leave unset to " +
					"use Google's default, which `setup.audience` shows. Removing it clears the override. Privileged.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 512),
					stringvalidator.RegexMatches(noSurroundingSpace, noSurroundingSpaceMsg),
				},
			},
			"service_account_email": schema.StringAttribute{
				MarkdownDescription: "The Google service account the identity acts as. Use one dedicated to this " +
					"identity. Privileged.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(254),
					stringvalidator.RegexMatches(gcpServiceAccountPattern,
						"must be a service account address: <name>@<project>.iam.gserviceaccount.com"),
				},
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "`service_account`: the token is the service account's own (Google Cloud " +
					"servers such as BigQuery, and Vertex AI). `domain_delegation`: the service account acts as the Workspace " +
					"user in `dwd_subject` (Drive, Docs, Sheets and Slides). Privileged.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(gcpModeServiceAccount, gcpModeDomainDelegation)},
			},
			"dwd_subject": schema.StringAttribute{
				MarkdownDescription: "The Workspace user a `domain_delegation` identity acts as. Required in that " +
					"mode and refused in `service_account` mode. Domain-wide delegation lets the service account " +
					"act as **any** user in the domain within the granted scopes, so use a dedicated robot user " +
					"that holds only what the agents need. Privileged.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(3, 254),
					stringvalidator.RegexMatches(noSurroundingSpace, noSurroundingSpaceMsg),
				},
			},
			"scope_ceiling": schema.SetAttribute{
				MarkdownDescription: "The most any server using this identity may ask Google for, as " +
					"`https://www.googleapis.com/auth/...` URLs. The identity's test mints a token for all of them. " +
					"Adding a scope is privileged; removing one applies at once.",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 20),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(gcpScopePattern,
						"must be a Google scope URL, https://www.googleapis.com/auth/...")),
				},
			},
			"allowed_provider_ids": schema.SetAttribute{
				MarkdownDescription: "The catalog MCP providers whose servers may use this identity (for example " +
					"the Google Drive provider's `provider_id` from `data.ferentin_mcp_providers`). Only platform " +
					"catalog providers that offer keyless Google access are accepted. Adding one is privileged; " +
					"removing one applies at once. May be `[]` for an identity only LLM providers use.",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtMost(50),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(uuidPattern, "must be a lower-case UUID")),
				},
			},
			"allowed_llm_provider_types": schema.SetAttribute{
				MarkdownDescription: "The LLM provider types whose instances may use this identity: " +
					"`google-vertex`, `anthropic-vertex`. Default none. Needs `mode = \"service_account\"` and `" +
					gcpCloudPlatformScope + "` in `scope_ceiling`. Adding one is privileged; removing one applies " +
					"at once.",
				Optional: true, Computed: true,
				ElementType: types.StringType,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf("google-vertex", "anthropic-vertex")),
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`active` or `disabled`. A disabled identity mints nothing. Default `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
				Validators:          []validator.String{stringvalidator.OneOf("active", "disabled")},
			},
			"confirm_privileged_change": schema.BoolAttribute{
				MarkdownDescription: "Set `true` to apply a privileged change. The plan names the MCP servers and " +
					"LLM providers it pauses, and the service accounts that call the servers; they resume when the identity's test passes against " +
					"the new configuration (`data.ferentin_gcp_workload_identity_test`).\n\n" +
					"**WriteOnly** (Terraform 1.11+): sent on the update it is configured for and never stored. " +
					"Remove it once the change is applied, so the next privileged change is a deliberate decision " +
					"again.",
				Optional:  true,
				WriteOnly: true,
			},

			"version": schema.Int64Attribute{
				MarkdownDescription: "Optimistic-concurrency version, sent as If-Match on every update and delete.",
				Computed:            true,
			},
			"config_version": schema.Int64Attribute{
				MarkdownDescription: "Moves on a privileged change only.",
				Computed:            true,
			},
			"tested_version": schema.Int64Attribute{
				MarkdownDescription: "The `config_version` the last passing test ran against.",
				Computed:            true,
			},
			"test_required": schema.BoolAttribute{
				MarkdownDescription: "True while no test has passed against the current configuration. Every " +
					"MCP server and LLM provider using the identity is paused meanwhile. Run `data.ferentin_gcp_workload_identity_test` " +
					"to clear it.",
				Computed: true,
			},
			"last_test_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 time of the last test.",
				Computed:            true,
			},
			"setup": schema.SingleNestedAttribute{
				MarkdownDescription: "What your Google Cloud configuration must name.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"issuer": schema.StringAttribute{Computed: true, MarkdownDescription: "The issuer URI the workload " +
						"identity pool's OIDC provider must name, exactly. One per tenant."},
					"jwks_uri": schema.StringAttribute{Computed: true, MarkdownDescription: "Where Google reads the " +
						"issuer's keys. Google finds it through the issuer's discovery document; do not upload a JWKS."},
					"subject": schema.StringAttribute{Computed: true, MarkdownDescription: "The assertion `sub`, which " +
						"the provider maps to `google.subject`."},
					"audience": schema.StringAttribute{Computed: true, MarkdownDescription: "The `aud` every assertion " +
						"carries."},
					"principal": schema.StringAttribute{Computed: true, MarkdownDescription: "The single principal to " +
						"grant on the service account. Never a `principalSet`."},
					"attribute_condition": schema.StringAttribute{Computed: true, MarkdownDescription: "The pool " +
						"provider's attribute condition."},
					"grant": schema.StringAttribute{Computed: true, MarkdownDescription: "What to grant the principal on " +
						"the service account: `roles/iam.workloadIdentityUser` in `service_account` mode, a custom role " +
						"holding only `iam.serviceAccounts.signJwt` in `domain_delegation` mode."},
				},
			},
			"created_at":           schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"created_by":           schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"updated_at":           schema.StringAttribute{Computed: true},
			"updated_by":           schema.StringAttribute{Computed: true},
			"managed_by":           schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"managed_by_client_id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"managed_by_module":    schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"last_modified_by":     schema.StringAttribute{Computed: true},
		},
	}
}

// ValidateConfig: dwd_subject goes with domain_delegation and nothing else, and
// Vertex LLM providers need a service_account identity that may mint
// cloud-platform tokens.
func (r *GCPWorkloadIdentityResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var mode, subject types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mode"), &mode)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dwd_subject"), &subject)...)
	var llmTypes, ceiling types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("allowed_llm_provider_types"), &llmTypes)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope_ceiling"), &ceiling)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(llmTypes.Elements()) > 0 {
		if mode.ValueString() == gcpModeDomainDelegation {
			resp.Diagnostics.AddAttributeError(path.Root("allowed_llm_provider_types"), "LLM providers need service_account mode",
				"A Vertex AI provider calls Google as the service account itself. Set mode = \"service_account\", "+
					"or use another identity for it.")
		}
		if known, has := setHas(ceiling, gcpCloudPlatformScope); known && !has {
			resp.Diagnostics.AddAttributeError(path.Root("scope_ceiling"), "Missing the Vertex AI scope",
				"allowed_llm_provider_types needs "+gcpCloudPlatformScope+" in scope_ceiling.")
		}
	}
	if mode.IsUnknown() || mode.IsNull() || subject.IsUnknown() {
		return
	}
	switch mode.ValueString() {
	case gcpModeDomainDelegation:
		if isUnsetString(subject) {
			resp.Diagnostics.AddAttributeError(path.Root("dwd_subject"), "Missing Workspace user",
				"mode = \"domain_delegation\" needs dwd_subject: the Workspace user the identity acts as.")
		}
	case gcpModeServiceAccount:
		if !isUnsetString(subject) {
			resp.Diagnostics.AddAttributeError(path.Root("dwd_subject"), "Workspace user not allowed",
				"dwd_subject is only for mode = \"domain_delegation\". Remove it, or change the mode.")
		}
	}
}

// setHas reports whether a set of strings holds v. known is false while an
// unknown element could still turn out to be v.
func setHas(s types.Set, v string) (known, has bool) {
	known = !s.IsUnknown()
	for _, e := range s.Elements() {
		if e.IsUnknown() {
			known = false
		} else if str, ok := e.(types.String); ok && str.ValueString() == v {
			return true, true
		}
	}
	return known, false
}

// ModifyPlan refuses an unconfirmed privileged change at plan time and names
// the servers a privileged change pauses, so the confirmation is made with
// the blast radius on screen rather than discovered as a 409 at apply.
func (r *GCPWorkloadIdentityResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // create or destroy
	}
	var plan, state GCPWorkloadIdentityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	changed, known := gcpPrivilegedChanges(ctx, state, plan)
	if !known || len(changed) == 0 {
		return
	}
	var confirm types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("confirm_privileged_change"), &confirm)...)
	if resp.Diagnostics.HasError() {
		return
	}
	confirmed := !confirm.IsNull() && !confirm.IsUnknown() && confirm.ValueBool()

	servers := "Could not list the servers using this identity."
	if r.sdk != nil {
		list, err := r.sdk.GCPWorkloadIdentities().Servers(ctx, r.resolveTenant(state.TenantID), state.IdentityID.ValueString())
		if err == nil {
			servers = describeGCPIdentityServers(list)
		}
		if members := setMembers(ctx, state.AllowedLLMProviderTypes); len(members) > 0 {
			llms, err := r.sdk.GCPWorkloadIdentities().LLMProviders(ctx, r.resolveTenant(state.TenantID), state.IdentityID.ValueString())
			if err != nil {
				servers += "\n\nCould not list the LLM providers using this identity."
			} else {
				servers += "\n\n" + describeGCPIdentityLLMProviders(llms)
			}
		}
	}
	summary := "Changing " + strings.Join(changed, ", ") + " is a privileged change"
	detail := servers + "\n\nEach of them is paused until the identity's test passes against the new " +
		"configuration (data.ferentin_gcp_workload_identity_test)."
	if !confirmed {
		resp.Diagnostics.AddAttributeError(path.Root("confirm_privileged_change"), summary,
			detail+"\n\nReview them, then set confirm_privileged_change = true to apply.")
		return
	}
	resp.Diagnostics.AddAttributeWarning(path.Root("confirm_privileged_change"), summary, detail)
}

// gcpPrivilegedChanges names the privileged fields that differ between state
// and plan, in the platform's terms. known is false while any of them is
// unknown, in which case nothing can be said at plan time and the platform's
// own 409 is the backstop.
func gcpPrivilegedChanges(ctx context.Context, state, plan GCPWorkloadIdentityResourceModel) (changed []string, known bool) {
	for _, f := range []struct {
		name        string
		before, now types.String
	}{
		{"the provider", state.WifProvider, plan.WifProvider},
		{"the audience override", state.JwtAudienceOverride, plan.JwtAudienceOverride},
		{"the service account", state.ServiceAccountEmail, plan.ServiceAccountEmail},
		{"the mode", state.Mode, plan.Mode},
		{"the Workspace user", state.DwdSubject, plan.DwdSubject},
	} {
		if f.now.IsUnknown() {
			return nil, false
		}
		if f.before.ValueString() != f.now.ValueString() {
			changed = append(changed, f.name)
		}
	}
	for _, f := range []struct {
		name        string
		before, now types.Set
	}{
		{"the scope ceiling (a scope added)", state.ScopeCeiling, plan.ScopeCeiling},
		{"the allowed providers (a provider added)", state.AllowedProviderIDs, plan.AllowedProviderIDs},
		{"the allowed LLM provider types (a type added)", state.AllowedLLMProviderTypes, plan.AllowedLLMProviderTypes},
	} {
		if f.now.IsUnknown() {
			return nil, false
		}
		before, now := setMembers(ctx, f.before), setMembers(ctx, f.now)
		for v := range now {
			if _, had := before[v]; !had {
				changed = append(changed, f.name)
				break
			}
		}
	}
	return changed, true
}

func describeGCPIdentityServers(list []adminapi.GCPWorkloadIdentityServer) string {
	if len(list) == 0 {
		return "No MCP server uses this identity yet."
	}
	lines := make([]string, 0, len(list))
	for _, s := range list {
		name := ""
		if s.InstanceName != nil {
			name = *s.InstanceName
		}
		if s.DisplayName != nil && *s.DisplayName != "" && *s.DisplayName != name {
			name += " (" + *s.DisplayName + ")"
		}
		callers := "callers: none named"
		if s.Callers != nil && len(*s.Callers) > 0 {
			callers = "callers: " + strings.Join(*s.Callers, ", ")
		}
		if s.CallersNamed != nil && !*s.CallersNamed {
			callers += "; a policy grants it without naming its callers, so it cannot mint"
		}
		lines = append(lines, "  - "+name+" ("+callers+")")
	}
	return fmt.Sprintf("%d MCP server(s) use this identity:\n%s", len(list), strings.Join(lines, "\n"))
}

func describeGCPIdentityLLMProviders(list []adminapi.GCPWorkloadIdentityLLMProvider) string {
	if len(list) == 0 {
		return "No LLM provider uses this identity yet."
	}
	lines := make([]string, 0, len(list))
	for _, p := range list {
		line := "  - " + strPtrToTF(p.InstanceName).ValueString() + " (" + enumPtrToTF(p.ProviderType).ValueString()
		if p.Enabled != nil && !*p.Enabled {
			line += ", disabled"
		}
		lines = append(lines, line+")")
	}
	return fmt.Sprintf("%d LLM provider(s) use this identity:\n%s", len(list), strings.Join(lines, "\n"))
}

func (r *GCPWorkloadIdentityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan GCPWorkloadIdentityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)

	body := adminapi.GCPWorkloadIdentityCreate{
		Name:                plan.Name.ValueString(),
		WifProvider:         plan.WifProvider.ValueString(),
		ServiceAccountEmail: plan.ServiceAccountEmail.ValueString(),
		Mode:                adminapi.GCPWorkloadIdentityCreateMode(plan.Mode.ValueString()),
	}
	setStringPtr(plan.Description, &body.Description)
	setStringPtr(plan.JwtAudienceOverride, &body.JwtAudienceOverride)
	setStringPtr(plan.DwdSubject, &body.DwdSubject)
	scopes := sortedSetStrings(ctx, plan.ScopeCeiling)
	body.ScopeCeiling = &scopes
	providers, ok := providerIDs(ctx, plan.AllowedProviderIDs, &resp.Diagnostics)
	if !ok {
		return
	}
	body.AllowedProviderIds = &providers
	body.AllowedLlmProviderTypes = llmProviderTypes[gen.GcpWorkloadIdentityCreateRequestAllowedLlmProviderTypes](
		ctx, plan.AllowedLLMProviderTypes, types.SetNull(types.StringType))
	if !plan.Status.IsNull() && !plan.Status.IsUnknown() {
		v := adminapi.GCPWorkloadIdentityCreateStatus(plan.Status.ValueString())
		body.Status = &v
	}

	out, err := r.sdk.GCPWorkloadIdentities().Create(ctx, tenantID, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to create Google workload identity", err)
		return
	}
	state := gcpWorkloadIdentityToModel(tenantID, out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *GCPWorkloadIdentityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state GCPWorkloadIdentityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	out, err := r.sdk.GCPWorkloadIdentities().Get(ctx, tenantID, state.IdentityID.ValueString())
	if err != nil {
		if errors.Is(err, adminapi.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		addSDKError(&resp.Diagnostics, "Failed to read Google workload identity", err)
		return
	}
	refreshed := gcpWorkloadIdentityToModel(tenantID, out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *GCPWorkloadIdentityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state GCPWorkloadIdentityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var confirm types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("confirm_privileged_change"), &confirm)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, ok := gcpIdentityUpdateBody(ctx, state, plan, &resp.Diagnostics)
	if !ok {
		return
	}
	if !confirm.IsNull() && !confirm.IsUnknown() && confirm.ValueBool() {
		t := true
		body.ConfirmPrivilegedChange = &t
	}

	tenantID := r.resolveTenant(state.TenantID)
	version := strconv.FormatInt(state.Version.ValueInt64(), 10)
	out, err := r.sdk.GCPWorkloadIdentities().Update(ctx, tenantID, state.IdentityID.ValueString(), version, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to update Google workload identity", err)
		return
	}
	refreshed := gcpWorkloadIdentityToModel(tenantID, out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

// gcpIdentityUpdateBody builds the PATCH. Every configured field is sent; the
// platform decides what changed. A removed description or audience override is
// sent as "" (clear), since PATCH reads an absent field as "keep".
func gcpIdentityUpdateBody(ctx context.Context, state, plan GCPWorkloadIdentityResourceModel, diags interface {
	AddAttributeError(path.Path, string, string)
}) (adminapi.GCPWorkloadIdentityUpdate, bool) {
	body := adminapi.GCPWorkloadIdentityUpdate{}
	setStringPtr(plan.Name, &body.Name)
	body.Description = clearableString(plan.Description, state.Description)
	setStringPtr(plan.WifProvider, &body.WifProvider)
	setStringPtr(plan.ServiceAccountEmail, &body.ServiceAccountEmail)
	setStringPtr(plan.DwdSubject, &body.DwdSubject)
	body.JwtAudienceOverride = clearableString(plan.JwtAudienceOverride, state.JwtAudienceOverride)
	if !plan.Mode.IsNull() && !plan.Mode.IsUnknown() {
		v := adminapi.GCPWorkloadIdentityUpdateMode(plan.Mode.ValueString())
		body.Mode = &v
	}
	if !plan.Status.IsNull() && !plan.Status.IsUnknown() {
		v := adminapi.GCPWorkloadIdentityUpdateStatus(plan.Status.ValueString())
		body.Status = &v
	}
	if !plan.ScopeCeiling.IsNull() && !plan.ScopeCeiling.IsUnknown() {
		scopes := sortedSetStrings(ctx, plan.ScopeCeiling)
		body.ScopeCeiling = &scopes
	}
	if !plan.AllowedProviderIDs.IsNull() && !plan.AllowedProviderIDs.IsUnknown() {
		ids := sortedSetStrings(ctx, plan.AllowedProviderIDs)
		parsed := make([]adminapi.UUID, 0, len(ids))
		for _, s := range ids {
			u, err := parseUUID(s)
			if err != nil {
				diags.AddAttributeError(path.Root("allowed_provider_ids"), "Invalid UUID", s)
				return body, false
			}
			parsed = append(parsed, u)
		}
		body.AllowedProviderIds = &parsed
	}
	body.AllowedLlmProviderTypes = llmProviderTypes[gen.GcpWorkloadIdentityUpdateRequestAllowedLlmProviderTypes](
		ctx, plan.AllowedLLMProviderTypes, state.AllowedLLMProviderTypes)
	return body, true
}

// llmProviderTypes is the wire form of allowed_llm_provider_types. It is left
// out while both sides are empty, so an identity that never used it writes the
// same body to a platform that predates the field (#3619).
func llmProviderTypes[T ~string](ctx context.Context, plan, state types.Set) *[]T {
	want := sortedSetStrings(ctx, plan)
	if plan.IsUnknown() || len(want) == 0 && len(state.Elements()) == 0 {
		return nil
	}
	out := make([]T, 0, len(want))
	for _, v := range want {
		out = append(out, T(v))
	}
	return &out
}

// clearableString is the PATCH value of an Optional string that the platform
// clears on "": the planned value, "" when the config removed a stored value,
// and nil (keep) otherwise.
func clearableString(plan, state types.String) *string {
	if plan.IsUnknown() {
		return nil
	}
	if plan.IsNull() {
		if state.IsNull() {
			return nil
		}
		empty := ""
		return &empty
	}
	v := plan.ValueString()
	return &v
}

func (r *GCPWorkloadIdentityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state GCPWorkloadIdentityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	version := strconv.FormatInt(state.Version.ValueInt64(), 10)
	err := r.sdk.GCPWorkloadIdentities().Delete(ctx, tenantID, state.IdentityID.ValueString(), version)
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to delete Google workload identity", err)
	}
}

func (r *GCPWorkloadIdentityResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	var tenantID, id string
	switch len(parts) {
	case 1:
		tenantID = r.tenantID
		id = parts[0]
	case 2:
		tenantID = parts[0]
		id = parts[1]
	}
	if tenantID == "" {
		resp.Diagnostics.AddError("Cannot determine tenant for import",
			"Pass `<tenant_id>/<identity_id>` or configure `tenant_id` on the provider block.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenantID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("identity_id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tenantID+"/"+id)...)
}

func (r *GCPWorkloadIdentityResource) resolveTenant(perResource types.String) string {
	if !perResource.IsNull() && !perResource.IsUnknown() && perResource.ValueString() != "" {
		return perResource.ValueString()
	}
	return r.tenantID
}

// gcpWorkloadIdentityToModel maps the platform response into state.
// confirm_privileged_change is write-only and always null in state.
func gcpWorkloadIdentityToModel(tenantID string, g *adminapi.GCPWorkloadIdentity) GCPWorkloadIdentityResourceModel {
	m := GCPWorkloadIdentityResourceModel{
		TenantID:                types.StringValue(tenantID),
		ConfirmPrivilegedChange: types.BoolNull(),
	}
	if g.Id != nil {
		m.IdentityID = types.StringValue(g.Id.String())
	} else {
		m.IdentityID = types.StringNull()
	}
	m.ID = types.StringValue(tenantID + "/" + m.IdentityID.ValueString())
	m.Name = strPtrToTF(g.Name)
	m.Description = strPtrToTF(g.Description)
	m.WifProvider = strPtrToTF(g.WifProvider)
	m.JwtAudienceOverride = strPtrToTF(g.JwtAudienceOverride)
	m.ServiceAccountEmail = strPtrToTF(g.ServiceAccountEmail)
	m.Mode = enumPtrToTF(g.Mode)
	m.DwdSubject = strPtrToTF(g.DwdSubject)
	m.ScopeCeiling = stringSetValue(g.ScopeCeiling)
	if g.AllowedProviderIds != nil {
		ids := make([]string, 0, len(*g.AllowedProviderIds))
		for _, u := range *g.AllowedProviderIds {
			ids = append(ids, u.String())
		}
		m.AllowedProviderIDs = stringSetValue(&ids)
	} else {
		m.AllowedProviderIDs = types.SetNull(types.StringType)
	}
	// Absent from a platform that predates the field, which means none.
	m.AllowedLLMProviderTypes = stringSetValue(&[]string{})
	if g.AllowedLlmProviderTypes != nil {
		m.AllowedLLMProviderTypes = stringSetValue(g.AllowedLlmProviderTypes)
	}
	m.Status = enumPtrToTF(g.Status)
	m.Version = int64PtrToTF(g.Version)
	m.ConfigVersion = int64PtrToTF(g.ConfigVersion)
	m.TestedVersion = int64PtrToTF(g.TestedVersion)
	m.TestRequired = boolPtrOrDefault(g.TestRequired)
	m.LastTestAt = timePtrToTF(g.LastTestAt)
	m.Setup = gcpIdentitySetupToTF(g.Setup)
	m.CreatedAt = timePtrToTF(g.CreatedAt)
	m.CreatedBy = strPtrToTF(g.CreatedBy)
	m.UpdatedAt = timePtrToTF(g.UpdatedAt)
	m.UpdatedBy = strPtrToTF(g.UpdatedBy)
	m.ManagedBy = strPtrToTF(g.ManagedBy)
	m.ManagedByClientID = strPtrToTF(g.ManagedByClientId)
	m.ManagedByModule = strPtrToTF(g.ManagedByModule)
	m.LastModifiedBy = strPtrToTF(g.LastModifiedBy)
	return m
}

func gcpIdentitySetupToTF(s *adminapi.GCPWorkloadIdentitySetup) types.Object {
	if s == nil {
		return types.ObjectNull(gcpIdentitySetupAttrTypes)
	}
	obj, _ := types.ObjectValue(gcpIdentitySetupAttrTypes, map[string]attr.Value{
		"issuer":              strPtrToTF(s.Issuer),
		"jwks_uri":            strPtrToTF(s.JwksUri),
		"subject":             strPtrToTF(s.Subject),
		"audience":            strPtrToTF(s.Audience),
		"principal":           strPtrToTF(s.Principal),
		"attribute_condition": strPtrToTF(s.AttributeCondition),
		"grant":               strPtrToTF(s.Grant),
	})
	return obj
}

// stringSetValue converts a *[]string into a set. Nil maps to null.
func stringSetValue(p *[]string) types.Set {
	if p == nil {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, 0, len(*p))
	for _, s := range *p {
		elems = append(elems, types.StringValue(s))
	}
	sv, _ := types.SetValue(types.StringType, elems)
	return sv
}

// sortedSetStrings returns a set's strings sorted, so the request body is
// stable across plans.
func sortedSetStrings(ctx context.Context, s types.Set) []string {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	_ = s.ElementsAs(ctx, &out, false)
	sort.Strings(out)
	return out
}

func setMembers(ctx context.Context, s types.Set) map[string]struct{} {
	out := map[string]struct{}{}
	for _, v := range sortedSetStrings(ctx, s) {
		out[v] = struct{}{}
	}
	return out
}

func providerIDs(ctx context.Context, s types.Set, diags interface {
	AddAttributeError(path.Path, string, string)
}) ([]adminapi.UUID, bool) {
	ids := sortedSetStrings(ctx, s)
	out := make([]adminapi.UUID, 0, len(ids))
	for _, v := range ids {
		u, err := parseUUID(v)
		if err != nil {
			diags.AddAttributeError(path.Root("allowed_provider_ids"), "Invalid UUID", v)
			return nil, false
		}
		out = append(out, u)
	}
	return out, true
}
