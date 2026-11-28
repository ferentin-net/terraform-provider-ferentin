package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// MCPGovernanceSettingsResource is the `ferentin_mcp_governance_settings`
// resource: the tenant's MCP fail posture (ferentin-platform GH #3372), what a
// tools/call check does when it cannot decide, per category, and whether a
// local MCP approval must pin one version of each package (GH #3475).
//
// One row per tenant, and it always reads: a tenant that never wrote it reads
// the closed defaults at version 0. So:
//
//   - Create adopts the row, as ferentin_endpoint_policy_settings does: it
//     reads the stored settings and writes over them with the stored version.
//   - The PUT replaces both postures, so a posture the config leaves out is
//     sent as stored (Optional + Computed + UseStateForUnknown; on Create, from
//     the read). localRequireVersionPin is kept when omitted, so it is sent only
//     when configured.
//   - The PUT takes the version in the body (expectedVersion), not If-Match; a
//     stale one answers 409.
//   - There is no DELETE. Destroy leaves the settings in force, with a warning.
type MCPGovernanceSettingsResource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type MCPGovernanceSettingsResourceModel struct {
	ID       types.String `tfsdk:"id"`
	TenantID types.String `tfsdk:"tenant_id"`

	AccessFailPosture      types.String `tfsdk:"access_fail_posture"`
	ContentFailPosture     types.String `tfsdk:"content_fail_posture"`
	LocalRequireVersionPin types.Bool   `tfsdk:"local_require_version_pin"`

	DefaultFailPosture types.String `tfsdk:"default_fail_posture"`
	Version            types.Int64  `tfsdk:"version"`
	UpdatedAt          types.String `tfsdk:"updated_at"`
	UpdatedBy          types.String `tfsdk:"updated_by"`
}

const (
	failPostureOpen   = "open"
	failPostureClosed = "closed"
)

func NewMCPGovernanceSettingsResource() resource.Resource { return &MCPGovernanceSettingsResource{} }

var (
	_ resource.Resource                = (*MCPGovernanceSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*MCPGovernanceSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*MCPGovernanceSettingsResource)(nil)
)

func (r *MCPGovernanceSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_governance_settings"
}

func (r *MCPGovernanceSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *MCPGovernanceSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	posture := []validator.String{stringvalidator.OneOf(failPostureOpen, failPostureClosed)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The tenant's MCP governance settings: what the gateway's `tools/call` checks do " +
			"when they **cannot decide** (a policy store or detector that does not answer), and whether " +
			"approving a local MCP server must pin one version of each package it runs.\n\n" +
			"`closed` refuses the call (JSON-RPC `-32013`, `data.type` `control_unavailable`); `open` lets it " +
			"through unchecked. A tenant that never set these runs `closed` for both. A change applies at " +
			"once on the replica that took it and on every replica within the refresh interval (30 seconds " +
			"by default).\n\n" +
			"One per tenant. Creating this resource adopts the tenant's settings, whatever they are, and " +
			"writes the configured values over them. A posture left out of the config is written back as " +
			"stored.\n\n" +
			"~> **Destroy does not reset anything.** The platform has no way to delete these settings, so " +
			"`terraform destroy` (or removing the block) drops the resource from state and leaves them in " +
			"force, with a warning.\n\n" +
			"Needs `policy:rw` or `mcp:policies:rw`. Opening the content posture needs `policy:rw`.\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_mcp_governance_settings.this <tenant_id>\n" +
			"```",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The tenant id.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Tenant to configure. Defaults to the provider's.",
				Optional:            true, Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"access_fail_posture": schema.StringAttribute{
				MarkdownDescription: "What the access checks (catalog verdict, governing-policy resolution, " +
					"request criteria, step-up) do when they cannot decide: `closed` refuses the call, " +
					"`open` lets it through unchecked. Omit to keep the current value (`closed` on a tenant " +
					"that never set it).",
				Optional: true, Computed: true,
				PlanModifiers: keep,
				Validators:    posture,
			},
			"content_fail_posture": schema.StringAttribute{
				MarkdownDescription: "What the content checks (output data protection, output sanitization) " +
					"do when they cannot decide: `closed` withholds the tool's result (the tool has already " +
					"run), `open` returns it unchecked. Omit to keep the current value (`closed` on a tenant " +
					"that never set it).\n\n" +
					"~> Setting `open` lets output data protection fail open, so it needs `policy:rw`, the " +
					"data protection scope; a token with only `mcp:policies:rw` is refused with 403. Closing " +
					"it needs either scope.",
				Optional: true, Computed: true,
				PlanModifiers: keep,
				Validators:    posture,
			},
			"local_require_version_pin": schema.BoolAttribute{
				MarkdownDescription: "Require that approving a local MCP server approves one version of each " +
					"package it runs. When `true`, an approval whose key would release every version " +
					"(`npx -y @scope/pkg`, `uvx pkg`, an image by tag) is refused with 409 " +
					"`VERSION_PIN_REQUIRED`, including a `ferentin_mcp_local_server` whose `status` is " +
					"`approved` (see its `version_pin`). Servers already approved keep their approval. " +
					"Omit to keep the current value (`false` until the tenant turns it on).",
				Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"default_fail_posture": schema.StringAttribute{
				MarkdownDescription: "Read-only. The platform default for both categories, which a tenant " +
					"with no settings gets.",
				Computed: true,
			},
			"version": schema.Int64Attribute{
				MarkdownDescription: "The settings' version, sent back as `expectedVersion` so a concurrent " +
					"edit is refused with 409 rather than overwritten. 0 until the tenant first writes them.",
				Computed: true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "When the settings were last written. Null until the first write.",
				Computed:            true,
			},
			"updated_by": schema.StringAttribute{
				MarkdownDescription: "The `sub` of the admin (or client) that last wrote the settings.",
				Computed:            true,
			},
		},
	}
}

func (r *MCPGovernanceSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config MCPGovernanceSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)
	// Adopt: the row always reads, so its version and any posture the config
	// leaves out come from it.
	current, err := r.sdk.MCPGovernanceSettings().Get(ctx, tenantID)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to read MCP governance settings", err)
		return
	}
	body := governanceToWrite(plan, config, governanceToModel(tenantID, current))
	got, err := r.sdk.MCPGovernanceSettings().Put(ctx, tenantID, body)
	if err != nil {
		addGovernanceWriteError(&resp.Diagnostics, "Failed to write MCP governance settings", err, body, current)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, governanceToModel(tenantID, got))...)
}

func (r *MCPGovernanceSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MCPGovernanceSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	got, err := r.sdk.MCPGovernanceSettings().Get(ctx, tenantID)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to read MCP governance settings", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, governanceToModel(tenantID, got))...)
}

func (r *MCPGovernanceSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config MCPGovernanceSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	body := governanceToWrite(plan, config, state)
	got, err := r.sdk.MCPGovernanceSettings().Put(ctx, tenantID, body)
	if err != nil {
		addGovernanceWriteError(&resp.Diagnostics, "Failed to update MCP governance settings", err, body, nil)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, governanceToModel(tenantID, got))...)
}

// Delete calls nothing: the platform cannot delete the settings, and writing
// the defaults on destroy would change enforcement as a side effect of
// removing a block.
func (r *MCPGovernanceSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MCPGovernanceSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.AddWarning("MCP governance settings removed from state, but STILL IN FORCE",
		fmt.Sprintf("The platform has no way to delete a tenant's MCP governance settings, so Terraform has "+
			"stopped managing them and left them as they are (access_fail_posture = %q, "+
			"content_fail_posture = %q, local_require_version_pin = %s). Change them in the admin console, "+
			"or apply the values you want before destroying.",
			state.AccessFailPosture.ValueString(), state.ContentFailPosture.ValueString(),
			state.LocalRequireVersionPin.String()))
}

func (r *MCPGovernanceSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the tenant id (a UUID), got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

func (r *MCPGovernanceSettingsResource) resolveTenant(perResource types.String) string {
	if !perResource.IsNull() && !perResource.IsUnknown() && perResource.ValueString() != "" {
		return perResource.ValueString()
	}
	return r.tenantID
}

// governanceToWrite builds the PUT. Both postures are required on the wire: a
// configured one is sent as planned, one left out as current holds it (the
// state on Update, the read on Create). The version pin is sent only when
// configured, since the platform keeps it when omitted.
func governanceToWrite(plan, config, current MCPGovernanceSettingsResourceModel) adminapi.MCPGovernanceSettingsWrite {
	pick := func(planned, cfg, cur types.String) string {
		if !cfg.IsNull() && !planned.IsUnknown() {
			return planned.ValueString()
		}
		if !cur.IsNull() && !cur.IsUnknown() && cur.ValueString() != "" {
			return cur.ValueString()
		}
		return failPostureClosed
	}
	body := adminapi.MCPGovernanceSettingsWrite{
		AccessFailPosture: gen.TenantMcpGovernanceSettingsRequestAccessFailPosture(
			pick(plan.AccessFailPosture, config.AccessFailPosture, current.AccessFailPosture)),
		ContentFailPosture: gen.TenantMcpGovernanceSettingsRequestContentFailPosture(
			pick(plan.ContentFailPosture, config.ContentFailPosture, current.ContentFailPosture)),
	}
	if !current.Version.IsNull() && !current.Version.IsUnknown() {
		v := int32(current.Version.ValueInt64())
		body.ExpectedVersion = &v
	}
	if !config.LocalRequireVersionPin.IsNull() && !plan.LocalRequireVersionPin.IsUnknown() {
		pin := plan.LocalRequireVersionPin.ValueBool()
		body.LocalRequireVersionPin = &pin
	}
	return body
}

func governanceToModel(tenantID string, g *adminapi.MCPGovernanceSettings) MCPGovernanceSettingsResourceModel {
	return MCPGovernanceSettingsResourceModel{
		ID:                 types.StringValue(tenantID),
		TenantID:           types.StringValue(tenantID),
		AccessFailPosture:  enumPtrToTF(g.AccessFailPosture),
		ContentFailPosture: enumPtrToTF(g.ContentFailPosture),
		DefaultFailPosture: enumPtrToTF(g.DefaultFailPosture),
		// False until the tenant turns it on, and absent on a platform build
		// that predates it: both read as false.
		LocalRequireVersionPin: types.BoolValue(g.LocalRequireVersionPin != nil && *g.LocalRequireVersionPin),
		UpdatedAt:              timePtrToTF(g.UpdatedAt),
		UpdatedBy:              strPtrToTF(g.UpdatedBy),
		Version:                int32PtrToTF(g.Version),
	}
}

// addGovernanceWriteError names the two refusals this PUT has its own reasons
// for: a 409 is a concurrent edit (the version moved), and a 403 on a write
// that opens the content posture is the policy:rw rule. current is the read
// Create made, or nil on Update.
func addGovernanceWriteError(diags *diag.Diagnostics, op string, err error,
	body adminapi.MCPGovernanceSettingsWrite, current *adminapi.MCPGovernanceSettings) {
	opensContent := string(body.ContentFailPosture) == failPostureOpen &&
		(current == nil || current.ContentFailPosture == nil || string(*current.ContentFailPosture) != failPostureOpen)
	switch {
	case errors.Is(err, adminapi.ErrConflict):
		diags.AddError(fmt.Sprintf("%s — changed by someone else", op),
			"Another admin wrote the tenant's MCP governance settings since Terraform last read them, so "+
				"the platform refused to overwrite that change. Run `terraform plan` to see it, then "+
				"re-apply.\n\nDetails: "+err.Error())
	case errors.Is(err, adminapi.ErrForbidden) && opensContent:
		diags.AddError(fmt.Sprintf("%s — opening the content posture needs policy:rw", op),
			"content_fail_posture = \"open\" lets output data protection fail open, so the platform "+
				"requires `policy:rw` (the data protection scope) for it; `mcp:policies:rw` alone can only "+
				"close it. Grant the provider's client `policy:rw`, or keep content_fail_posture = "+
				"\"closed\".\n\nDetails: "+err.Error())
	default:
		addSDKError(diags, op, err)
	}
}
