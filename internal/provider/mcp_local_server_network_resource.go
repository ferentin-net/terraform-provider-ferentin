package provider

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// MCPLocalServerNetworkResource is the `ferentin_mcp_local_server_network`
// resource: the hosts a local MCP server's processes may reach
// (ferentin-platform#3685). See mcp_local_server_settings_shared.go for the
// lifecycle.
type MCPLocalServerNetworkResource struct{ tenantResource }

type MCPLocalServerNetworkResourceModel struct {
	ID       types.String `tfsdk:"id"`
	TenantID types.String `tfsdk:"tenant_id"`
	ServerID types.String `tfsdk:"server_id"`
	Mode     types.String `tfsdk:"mode"`
	Hosts    types.Set    `tfsdk:"hosts"`
	Reason   types.String `tfsdk:"reason"`

	StoredHosts       types.Set    `tfsdk:"stored_hosts"`
	OverridesServerID types.String `tfsdk:"overrides_server_id"`
	Version           types.Int64  `tfsdk:"version"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
	UpdatedBy         types.String `tfsdk:"updated_by"`
}

func NewMCPLocalServerNetworkResource() resource.Resource { return &MCPLocalServerNetworkResource{} }

var (
	_ resource.ResourceWithConfigure      = (*MCPLocalServerNetworkResource)(nil)
	_ resource.ResourceWithImportState    = (*MCPLocalServerNetworkResource)(nil)
	_ resource.ResourceWithValidateConfig = (*MCPLocalServerNetworkResource)(nil)
)

func (r *MCPLocalServerNetworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_local_server_network"
}

func (r *MCPLocalServerNetworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := localSettingAttributes("`report`: a dry run. Nothing is dropped, and what would have been is " +
		"recorded on the server's destinations in the console. `enforce`: connections to any other host are " +
		"dropped. `off`: the network is never held, overriding any list the server would inherit.")
	attrs["hosts"] = schema.SetAttribute{
		MarkdownDescription: "The hosts the server may reach, up to 64: a host name, `*.` before a name of two " +
			"labels or more, or an IP address, with no scheme or port. Required with `report` and `enforce`, " +
			"where `[]` allows loopback only; not allowed with `off`. The platform normalizes them (case, a " +
			"trailing dot, IPv6 spelling, international names); `stored_hosts` shows the result.",
		Optional: true, ElementType: types.StringType,
		Validators: []validator.Set{
			setvalidator.SizeAtMost(64),
			setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
		},
	}
	attrs["stored_hosts"] = schema.SetAttribute{
		MarkdownDescription: "The hosts as the platform stores them and devices match them.",
		Computed:            true, ElementType: types.StringType,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The hosts a local MCP server may reach on the network. The endpoint holds every " +
			"process the server starts to them.\n\n" +
			"A server with no setting of its own takes the one of a related approved server that has one, then " +
			"its catalog entry's default. This resource gives the server its own, and destroying it goes back " +
			"to inheriting. Start with `report`, review the would-be drops in the console, then `enforce`.\n\n" +
			"Only a server Ferentin starts can be held; the platform refuses a remote one, or one found already " +
			"running.\n\n" +
			"Needs `mcp:servers:rw`.\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_mcp_local_server_network.example <tenant_id>/<server_id>\n" +
			"```",
		Attributes: attrs,
	}
}

func (r *MCPLocalServerNetworkResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var mode types.String
	var hosts types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mode"), &mode)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("hosts"), &hosts)...)
	if resp.Diagnostics.HasError() || mode.IsUnknown() || mode.IsNull() || hosts.IsUnknown() {
		return
	}
	switch off := mode.ValueString() == localSettingOff; {
	case off && len(hosts.Elements()) > 0:
		resp.Diagnostics.AddAttributeError(path.Root("hosts"), "hosts is not used with mode = \"off\"",
			"Remove hosts, or set mode to report or enforce.")
	case !off && hosts.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("hosts"), "Missing hosts",
			"mode = \""+mode.ValueString()+"\" needs hosts. To allow loopback only, set hosts = [].")
	}
}

func (r *MCPLocalServerNetworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan MCPLocalServerNetworkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID, serverID := r.resolveTenant(plan.TenantID), plan.ServerID.ValueString()
	current, err := r.sdk.MCPLocalServers().GetNetwork(ctx, tenantID, serverID)
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to read the server's network setting", err)
		return
	}
	if mode := ownMode(current.OwnMode); mode != localSettingInherit {
		addLocalSettingExists(&resp.Diagnostics, "network", tenantID, serverID, mode)
		return
	}
	got, err := r.sdk.MCPLocalServers().SetNetwork(ctx, tenantID, serverID, localSettingVersion(current.Version), localNetworkToWrite(ctx, plan))
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to set the server's network", err)
		return
	}
	plan.TenantID = types.StringValue(tenantID)
	state := localNetworkToModel(plan, got, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *MCPLocalServerNetworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MCPLocalServerNetworkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.TenantID = types.StringValue(r.resolveTenant(state.TenantID))
	got, err := r.sdk.MCPLocalServers().GetNetwork(ctx, state.TenantID.ValueString(), state.ServerID.ValueString())
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to read the server's network setting", err)
		return
	}
	if err != nil || ownMode(got.OwnMode) == localSettingInherit {
		resp.State.RemoveResource(ctx)
		return
	}
	refreshed := localNetworkToModel(state, got, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPLocalServerNetworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state MCPLocalServerNetworkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.TenantID = types.StringValue(r.resolveTenant(state.TenantID))
	version := state.Version.ValueInt64()
	got, err := r.sdk.MCPLocalServers().SetNetwork(ctx, plan.TenantID.ValueString(), state.ServerID.ValueString(),
		localSettingVersion(&version), localNetworkToWrite(ctx, plan))
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to update the server's network", err)
		return
	}
	refreshed := localNetworkToModel(plan, got, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPLocalServerNetworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MCPLocalServerNetworkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	version := state.Version.ValueInt64()
	_, err := r.sdk.MCPLocalServers().SetNetwork(ctx, r.resolveTenant(state.TenantID), state.ServerID.ValueString(),
		localSettingVersion(&version), adminapi.MCPLocalServerNetworkWrite{Mode: localSettingInherit})
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to remove the server's network setting", err)
	}
}

func (r *MCPLocalServerNetworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importLocalSetting(ctx, req, resp, r.tenantID)
}

func localNetworkToWrite(ctx context.Context, m MCPLocalServerNetworkResourceModel) adminapi.MCPLocalServerNetworkWrite {
	return adminapi.MCPLocalServerNetworkWrite{
		Mode:   gen.LocalMcpNetworkSettingRequestMode(m.Mode.ValueString()),
		Hosts:  optionalSetToSDK(ctx, m.Hosts),
		Reason: stringPtrOrNil(m.Reason),
	}
}

// localNetworkToModel maps the response into state. hosts keeps the
// configured spelling for as long as the stored hosts are the ones it was
// stored as (always, right after a write); once they differ, someone else
// changed them, and hosts shows theirs so the plan does.
func localNetworkToModel(prior MCPLocalServerNetworkResourceModel, got *adminapi.MCPLocalServerNetwork, written bool) MCPLocalServerNetworkResourceModel {
	m := prior
	m.ID = types.StringValue(prior.TenantID.ValueString() + "/" + prior.ServerID.ValueString())
	m.Mode = types.StringValue(ownMode(got.OwnMode))
	stored := setFromSDK(got.Hosts, stringSetValue(&[]string{}))
	switch {
	case written, stored.Equal(prior.StoredHosts):
	case m.Mode.ValueString() == localSettingOff:
		m.Hosts = types.SetNull(types.StringType)
	default:
		m.Hosts = stored
	}
	m.StoredHosts = stored
	m.OverridesServerID = strPtrToTF(got.OverridesServerId)
	m.Version = int64PtrToTF(got.Version)
	m.LastModifiedBy = enumPtrToTF(got.LastModifiedBy)
	m.UpdatedAt = timePtrToTF(got.UpdatedAt)
	m.UpdatedBy = strPtrToTF(got.UpdatedBy)
	return m
}
