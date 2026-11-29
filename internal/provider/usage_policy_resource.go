package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// UsagePolicyResource is `ferentin_usage_policy`: limits on tokens, dollars
// and one MCP server's units, per minute, day or month (ferentin-platform
// #3497, #3501). The platform calls the stored object a token quota policy;
// the API and this resource call it a usage policy.
//
// Not managed here: `alert_config` (budget threshold alerts). An update never
// sends it, so alerts set in the console survive an apply.
type UsagePolicyResource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type UsagePolicyResourceModel struct {
	ID       types.String `tfsdk:"id"`
	TenantID types.String `tfsdk:"tenant_id"`
	PolicyID types.String `tfsdk:"policy_id"`

	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Priority        types.Int64  `tfsdk:"priority"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	Scope           types.String `tfsdk:"scope"`
	Action          types.String `tfsdk:"action"`
	CostTraffic     types.String `tfsdk:"cost_traffic"`
	PeriodAnchorDay types.Int64  `tfsdk:"period_anchor_day"`

	TokenLimits *UsagePolicyTokenLimitsModel `tfsdk:"token_limits"`
	CostLimits  *UsagePolicyCostLimitsModel  `tfsdk:"cost_limits"`
	UnitLimits  *UsagePolicyUnitLimitsModel  `tfsdk:"unit_limits"`
	Criteria    []PolicyCriteriaModel        `tfsdk:"criteria"`
	EdgeTargets *UsagePolicyEdgeTargetsModel `tfsdk:"edge_targets"`

	Version           types.Int64  `tfsdk:"version"`
	CreatedAt         types.String `tfsdk:"created_at"`
	CreatedBy         types.String `tfsdk:"created_by"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
	UpdatedBy         types.String `tfsdk:"updated_by"`
	ManagedBy         types.String `tfsdk:"managed_by"`
	ManagedByClientID types.String `tfsdk:"managed_by_client_id"`
	ManagedByModule   types.String `tfsdk:"managed_by_module"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
}

type UsagePolicyTokenLimitsModel struct {
	TokensPerMinute types.Int64 `tfsdk:"tokens_per_minute"`
	TokensPerDay    types.Int64 `tfsdk:"tokens_per_day"`
	TokensPerMonth  types.Int64 `tfsdk:"tokens_per_month"`
}

type UsagePolicyCostLimitsModel struct {
	CostPerMinute types.Float64 `tfsdk:"cost_per_minute"`
	CostPerDay    types.Float64 `tfsdk:"cost_per_day"`
	CostPerMonth  types.Float64 `tfsdk:"cost_per_month"`
}

type UsagePolicyUnitLimitsModel struct {
	MCPInstanceID  types.String  `tfsdk:"mcp_instance_id"`
	Pool           types.String  `tfsdk:"pool"`
	UnitsPerMinute types.Float64 `tfsdk:"units_per_minute"`
	UnitsPerDay    types.Float64 `tfsdk:"units_per_day"`
	UnitsPerMonth  types.Float64 `tfsdk:"units_per_month"`
}

type UsagePolicyEdgeTargetsModel struct {
	PublicEdge types.Bool `tfsdk:"public_edge"`
	SiteIDs    types.List `tfsdk:"site_ids"`
}

// The platform's bounds (TokenQuotaPolicyCreateRequest), checked at plan so a
// value it would refuse never reaches an apply.
const (
	usageMaxTokensPerMinute = 100_000_000
	usageMaxTokensPerDay    = 10_000_000_000
	usageMaxTokensPerMonth  = 1_000_000_000_000
	usageMaxCostPerMinute   = 1_000_000.0
	usageMaxCostPerDay      = 10_000_000.0
	usageMaxCostPerMonth    = 100_000_000.0
	usageMaxUnits           = 1_000_000_000_000.0
)

var usagePoolPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func NewUsagePolicyResource() resource.Resource { return &UsagePolicyResource{} }

var (
	_ resource.Resource                   = (*UsagePolicyResource)(nil)
	_ resource.ResourceWithConfigure      = (*UsagePolicyResource)(nil)
	_ resource.ResourceWithImportState    = (*UsagePolicyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*UsagePolicyResource)(nil)
)

func (r *UsagePolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_usage_policy"
}

func (r *UsagePolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *UsagePolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	positive := func(max float64) []validator.Float64 {
		return []validator.Float64{positiveFloat64AtMost{max: max}}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A usage policy: limits on tokens, dollars or one MCP server's units, per " +
			"minute, day or month. A call that would pass a limit is refused (`action = \"ENFORCE\"`) or " +
			"only recorded (`\"MONITOR\"`). Set at least one of `token_limits`, `cost_limits` and " +
			"`unit_limits`.\n\n" +
			"Which callers share a budget is the `scope`: each user, each OAuth client, each LLM policy, " +
			"one budget for everyone `criteria` match (`SHARED`), or each MCP server connection " +
			"(`MCP_INSTANCE`). Monthly limits reset at 00:00 UTC on `period_anchor_day`.\n\n" +
			"Budget alerts (`alert_config`) are not managed by this resource; alerts set in the console " +
			"are left as they are.\n\n" +
			"## Import\n\n" +
			"Import with `<tenant_id>/<policy_id>`, or `<policy_id>` alone when the provider's " +
			"`tenant_id` is the policy's tenant:\n\n" +
			"```\n" +
			"terraform import ferentin_usage_policy.example <tenant_id>/<policy_id>\n" +
			"```",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite Terraform resource ID `<tenant_id>/<policy_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Tenant UUID. Defaults to the provider-level value; changing it replaces the policy.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"policy_id": schema.StringAttribute{
				MarkdownDescription: "Server-generated UUID of the policy.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Policy name. Unique within the tenant.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, 255)},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Optional description.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.UTF8LengthBetween(1, 1000)},
			},
			"priority": schema.Int64Attribute{
				MarkdownDescription: "Evaluation priority, 1 to 1000. Lower numbers are evaluated first.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 1000)},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the policy applies. Default `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"scope": schema.StringAttribute{
				MarkdownDescription: "Who shares a budget: `USER` (each user), `CLIENT` (each OAuth client), " +
					"`LLM_POLICY` (each LLM policy), `SHARED` (one budget for everyone `criteria` match) or " +
					"`MCP_INSTANCE` (each MCP server connection).",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf("USER", "CLIENT", "LLM_POLICY", "SHARED", "MCP_INSTANCE")},
			},
			"action": schema.StringAttribute{
				MarkdownDescription: "What happens to a call that would pass a limit: `ENFORCE` refuses it " +
					"(HTTP 429), `MONITOR` lets it through and records it, `DISABLED` does neither. Default `ENFORCE`.",
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("ENFORCE"),
				Validators: []validator.String{stringvalidator.OneOf("ENFORCE", "MONITOR", "DISABLED")},
			},
			"cost_traffic": schema.StringAttribute{
				MarkdownDescription: "Which spend `cost_limits` counts: `llm` (model calls, the default), " +
					"`mcp` (metered MCP tool calls) or `both`.",
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("llm"),
				Validators: []validator.String{stringvalidator.OneOf("llm", "mcp", "both")},
			},
			"period_anchor_day": schema.Int64Attribute{
				MarkdownDescription: "Day of the month, 1 to 28, on which monthly limits reset (00:00 UTC). Default `1`.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1),
				Validators:          []validator.Int64{int64validator.Between(1, 28)},
			},

			"token_limits": schema.SingleNestedAttribute{
				MarkdownDescription: "Limits on LLM tokens. Set at least one.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"tokens_per_minute": schema.Int64Attribute{
						MarkdownDescription: "Tokens per minute (sliding window).",
						Optional:            true,
						Validators:          []validator.Int64{int64validator.Between(1, usageMaxTokensPerMinute)},
					},
					"tokens_per_day": schema.Int64Attribute{
						MarkdownDescription: "Tokens per day (UTC).",
						Optional:            true,
						Validators:          []validator.Int64{int64validator.Between(1, usageMaxTokensPerDay)},
					},
					"tokens_per_month": schema.Int64Attribute{
						MarkdownDescription: "Tokens per month, from `period_anchor_day`.",
						Optional:            true,
						Validators:          []validator.Int64{int64validator.Between(1, usageMaxTokensPerMonth)},
					},
				},
			},
			"cost_limits": schema.SingleNestedAttribute{
				MarkdownDescription: "Limits on spend in US dollars, counting the traffic `cost_traffic` names. Set at least one.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"cost_per_minute": schema.Float64Attribute{
						MarkdownDescription: "Dollars per minute.",
						Optional:            true,
						Validators:          positive(usageMaxCostPerMinute),
					},
					"cost_per_day": schema.Float64Attribute{
						MarkdownDescription: "Dollars per day (UTC).",
						Optional:            true,
						Validators:          positive(usageMaxCostPerDay),
					},
					"cost_per_month": schema.Float64Attribute{
						MarkdownDescription: "Dollars per month, from `period_anchor_day`.",
						Optional:            true,
						Validators:          positive(usageMaxCostPerMonth),
					},
				},
			},
			"unit_limits": schema.SingleNestedAttribute{
				MarkdownDescription: "Limits on one MCP server connection's metered units, such as a " +
					"provider's credits. The server's card must declare the pool. Set at least one limit.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"mcp_instance_id": schema.StringAttribute{
						MarkdownDescription: "UUID of the MCP server connection whose units are counted: " +
							"`ferentin_mcp_server.<name>.server_id`.",
						Required:   true,
						Validators: []validator.String{uuidStringValidator{}},
					},
					"pool": schema.StringAttribute{
						MarkdownDescription: "A pool id from the server card's metering block, such as `credits`.",
						Required:            true,
						Validators: []validator.String{stringvalidator.RegexMatches(usagePoolPattern,
							"must be a pool id from the server's card: lowercase letters, digits, `_` and `-`, at most 64")},
					},
					"units_per_minute": schema.Float64Attribute{
						MarkdownDescription: "Units per minute.",
						Optional:            true,
						Validators:          positive(usageMaxUnits),
					},
					"units_per_day": schema.Float64Attribute{
						MarkdownDescription: "Units per day (UTC).",
						Optional:            true,
						Validators:          positive(usageMaxUnits),
					},
					"units_per_month": schema.Float64Attribute{
						MarkdownDescription: "Units per month, from `period_anchor_day`.",
						Optional:            true,
						Validators:          positive(usageMaxUnits),
					},
				},
			},

			"criteria": criteriaSchemaAttribute(criteriaSchemaOptions{
				Description: "Which calls the policy applies to. Each entry joins its `conditions` with " +
					"`operator`; entries are ANDed. With no criteria the policy applies to all traffic in the tenant.",
				TypeDescription:  "Criteria type. Server default applies if unset.",
				FieldDescription: "Field path to evaluate (e.g. `jwt.custom_claims.tier`, `client_id`).",
				ValueExample:     "`jsonencode(\"developer\")`",
			}),

			"edge_targets": schema.SingleNestedAttribute{
				MarkdownDescription: "Where the policy is enforced. Leave it out to apply everywhere: the " +
					"cloud gateway and every edge site. Set it to narrow that to the cloud gateway " +
					"(`public_edge = true`), named edge sites (`site_ids`), or both.",
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"public_edge": schema.BoolAttribute{
						MarkdownDescription: "Apply at the cloud gateway.",
						Optional:            true,
					},
					"site_ids": schema.ListAttribute{
						MarkdownDescription: "Edge sites to apply at.",
						Optional:            true,
						ElementType:         types.StringType,
					},
				},
			},

			"version": schema.Int64Attribute{
				MarkdownDescription: "Optimistic-concurrency version, sent as If-Match on update and delete.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 timestamp of creation.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Principal that created the policy.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 timestamp of the most recent update.",
				Computed:            true,
			},
			"updated_by": schema.StringAttribute{
				MarkdownDescription: "Principal that made the most recent update.",
				Computed:            true,
			},
			"managed_by": schema.StringAttribute{
				MarkdownDescription: "Provenance of the original creator. Immutable.",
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
				MarkdownDescription: "Provenance of the most recent writer; differs from `managed_by` after an edit elsewhere.",
				Computed:            true,
			},
		},
	}
}

// ValidateConfig refuses at plan what the platform would refuse at apply, and
// the configs it would store differently from how they were written (an empty
// limits block, an `edge_targets` that targets nothing), which would otherwise
// fail the apply with "Provider produced inconsistent result" after the write.
func (r *UsagePolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	limitBlocks := []struct {
		name   string
		fields []string
	}{
		{"token_limits", []string{"tokens_per_minute", "tokens_per_day", "tokens_per_month"}},
		{"cost_limits", []string{"cost_per_minute", "cost_per_day", "cost_per_month"}},
		{"unit_limits", []string{"units_per_minute", "units_per_day", "units_per_month"}},
	}
	anyBlock, anyUnknown := false, false
	for _, b := range limitBlocks {
		var obj types.Object
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(b.name), &obj)...)
		if obj.IsUnknown() {
			anyUnknown = true
			continue
		}
		if obj.IsNull() {
			continue
		}
		anyBlock = true
		set, unknown := objectHasAValue(obj, b.fields)
		if unknown {
			anyUnknown = true
			continue
		}
		if !set {
			resp.Diagnostics.AddAttributeError(path.Root(b.name), "No limit set",
				fmt.Sprintf("`%s` must set at least one of %s. Remove the block to have no %s.",
					b.name, "`"+strings.Join(b.fields, "`, `")+"`", strings.TrimSuffix(b.name, "s")))
		}
	}
	if !anyBlock && !anyUnknown {
		resp.Diagnostics.AddError("No limit set",
			"A usage policy must limit something: set `token_limits`, `cost_limits` or `unit_limits`.")
	}
	validateMCPInstanceScope(ctx, req, resp)

	var edge types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("edge_targets"), &edge)...)
	if !edge.IsNull() && !edge.IsUnknown() {
		attrs := edge.Attributes()
		public, _ := attrs["public_edge"].(basetypes.BoolValue)
		sites, _ := attrs["site_ids"].(basetypes.ListValue)
		if public.IsUnknown() || sites.IsUnknown() {
			return
		}
		if !(public.ValueBool()) && len(sites.Elements()) == 0 {
			resp.Diagnostics.AddAttributeError(path.Root("edge_targets"), "edge_targets targets nothing",
				"Set `public_edge = true`, list at least one site in `site_ids`, or remove `edge_targets` "+
					"to apply everywhere. The platform reads an `edge_targets` that names nowhere as no "+
					"`edge_targets` at all, which is the opposite of what it says.")
		}
	}
}

// validateMCPInstanceScope mirrors the platform's UsagePolicyShape: a budget
// per MCP server connection counts MCP traffic only, so it cannot carry token
// limits or dollar limits that count model calls.
func validateMCPInstanceScope(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var scope, costTraffic types.String
	var tokens, cost types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("scope"), &scope)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cost_traffic"), &costTraffic)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("token_limits"), &tokens)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cost_limits"), &cost)...)
	if scope.IsUnknown() || scope.ValueString() != "MCP_INSTANCE" {
		return
	}
	if !tokens.IsNull() && !tokens.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token_limits"), "Token limits on an MCP_INSTANCE policy",
			"`scope = \"MCP_INSTANCE\"` keeps one budget per MCP server connection, which counts MCP "+
				"traffic only. Remove `token_limits`, or use another scope.")
	}
	if !cost.IsNull() && !cost.IsUnknown() && !costTraffic.IsUnknown() &&
		(costTraffic.IsNull() || costTraffic.ValueString() != "mcp") {
		resp.Diagnostics.AddAttributeError(path.Root("cost_traffic"), "Model spend on an MCP_INSTANCE policy",
			"`scope = \"MCP_INSTANCE\"` counts MCP traffic only, so its `cost_limits` must count MCP "+
				"spend: set `cost_traffic = \"mcp\"` (it defaults to `llm`).")
	}
}

// objectHasAValue reports whether any of fields is non-null in obj, and
// whether any is unknown (in which case the answer is not known yet).
func objectHasAValue(obj types.Object, fields []string) (set bool, unknown bool) {
	attrs := obj.Attributes()
	for _, f := range fields {
		v, ok := attrs[f]
		if !ok {
			continue
		}
		if v.IsUnknown() {
			unknown = true
		} else if !v.IsNull() {
			set = true
		}
	}
	return set, unknown
}

func (r *UsagePolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan UsagePolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(plan.TenantID)
	body, diags := plan.toCreate(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	pol, err := r.sdk.UsagePolicies().Create(ctx, tenantID, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to create usage policy", err)
		return
	}
	state := usagePolicyToModel(tenantID, pol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *UsagePolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state UsagePolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	pol, err := r.sdk.UsagePolicies().Get(ctx, tenantID, state.PolicyID.ValueString())
	if err != nil {
		// The platform answers 404 only for a policy that does not exist
		// (ferentin-platform 6aa4eb85a); every other failure is an error here,
		// never a reason to forget the policy.
		if errors.Is(err, adminapi.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		addSDKError(&resp.Diagnostics, "Failed to read usage policy", err)
		return
	}
	refreshed := usagePolicyToModel(tenantID, pol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *UsagePolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state UsagePolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	body, diags := plan.toUpdate(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	version := strconv.FormatInt(state.Version.ValueInt64(), 10)
	pol, err := r.sdk.UsagePolicies().Update(ctx, tenantID, state.PolicyID.ValueString(), version, body)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to update usage policy", err)
		return
	}
	refreshed := usagePolicyToModel(tenantID, pol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *UsagePolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state UsagePolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tenantID := r.resolveTenant(state.TenantID)
	version := strconv.FormatInt(state.Version.ValueInt64(), 10)
	err := r.sdk.UsagePolicies().Delete(ctx, tenantID, state.PolicyID.ValueString(), version)
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to delete usage policy", err)
	}
}

func (r *UsagePolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	tenantID, policyID := r.tenantID, parts[0]
	if len(parts) == 2 {
		tenantID, policyID = parts[0], parts[1]
	}
	if tenantID == "" {
		resp.Diagnostics.AddError("Cannot determine tenant for import",
			"Pass `<tenant_id>/<policy_id>` or configure `tenant_id` on the provider block.")
		return
	}
	if _, err := parseUUID(policyID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("The policy id must be a UUID, got %q (from import ID %q).", policyID, req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenantID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("policy_id"), policyID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tenantID+"/"+policyID)...)
}

func (r *UsagePolicyResource) resolveTenant(perResource types.String) string {
	if !perResource.IsNull() && !perResource.IsUnknown() && perResource.ValueString() != "" {
		return perResource.ValueString()
	}
	return r.tenantID
}

// positiveFloat64AtMost requires 0 < value <= max: the platform's limits are
// exclusive of zero, which float64validator cannot say.
type positiveFloat64AtMost struct{ max float64 }

var _ validator.Float64 = positiveFloat64AtMost{}

func (v positiveFloat64AtMost) Description(_ context.Context) string {
	return fmt.Sprintf("must be greater than 0 and at most %g", v.max)
}

func (v positiveFloat64AtMost) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v positiveFloat64AtMost) ValidateFloat64(ctx context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if f := req.ConfigValue.ValueFloat64(); f <= 0 || f > v.max {
		resp.Diagnostics.AddAttributeError(req.Path, "Limit out of range",
			fmt.Sprintf("%g %s. Remove the attribute to have no such limit.", f, v.Description(ctx)))
	}
}

// uuidStringValidator requires a UUID. A literal name would be refused by the
// platform at apply; at plan the message can name the attribute to reference.
type uuidStringValidator struct{}

var _ validator.String = uuidStringValidator{}

func (uuidStringValidator) Description(_ context.Context) string { return "must be a UUID" }

func (v uuidStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uuidStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := parseUUID(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Not a UUID",
			fmt.Sprintf("%q is not a UUID. Reference `ferentin_mcp_server.<name>.server_id`.", req.ConfigValue.ValueString()))
	}
}
