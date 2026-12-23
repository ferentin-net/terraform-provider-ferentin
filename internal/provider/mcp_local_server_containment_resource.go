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

// MCPLocalServerContainmentResource is the `ferentin_mcp_local_server_containment`
// resource: the files and services a local MCP server's
// sandbox allows it (ferentin-platform#3631). See mcp_local_server_settings_shared.go for the
// lifecycle.
type MCPLocalServerContainmentResource struct{ tenantResource }

type MCPLocalServerContainmentResourceModel struct {
	ID       types.String `tfsdk:"id"`
	TenantID types.String `tfsdk:"tenant_id"`
	ServerID types.String `tfsdk:"server_id"`
	Mode     types.String `tfsdk:"mode"`
	Read     types.Set    `tfsdk:"read"`
	Write    types.Set    `tfsdk:"write"`
	Services types.Set    `tfsdk:"services"`
	Reason   types.String `tfsdk:"reason"`

	OverridesServerID types.String `tfsdk:"overrides_server_id"`
	Version           types.Int64  `tfsdk:"version"`
	LastModifiedBy    types.String `tfsdk:"last_modified_by"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
	UpdatedBy         types.String `tfsdk:"updated_by"`
}

func NewMCPLocalServerContainmentResource() resource.Resource {
	return &MCPLocalServerContainmentResource{}
}

var (
	_ resource.ResourceWithConfigure      = (*MCPLocalServerContainmentResource)(nil)
	_ resource.ResourceWithImportState    = (*MCPLocalServerContainmentResource)(nil)
	_ resource.ResourceWithValidateConfig = (*MCPLocalServerContainmentResource)(nil)
)

func (r *MCPLocalServerContainmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_local_server_containment"
}

func (r *MCPLocalServerContainmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := localSettingAttributes("`report`: a dry run. The server runs as before, and what the sandbox would " +
		"have refused is recorded. `enforce`: the server runs in the sandbox. `off`: it is never contained, " +
		"overriding any setting it would inherit.")
	pathDoc := "Absolute or `~/` paths, up to 64, with no `.` or `..` part and no trailing slash. The home folder " +
		"itself, the folders above it and anything in a credential folder (`~/.ssh`, `~/.aws`, " +
		"`~/Library/Keychains` and others) are refused."
	list := func(doc string) schema.SetAttribute {
		return schema.SetAttribute{
			MarkdownDescription: doc, Optional: true, ElementType: types.StringType,
			Validators: []validator.Set{
				setvalidator.SizeAtMost(64),
				setvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 1024)),
			},
		}
	}
	attrs["read"] = list("Files and folders the server may read, besides its working folder. " + pathDoc)
	attrs["write"] = list("Files and folders the server may read and write. A server that edits a project needs " +
		"the project here. " + pathDoc + " So is any path whose contents run later outside the sandbox, such " +
		"as shell startup files, `~/Library/LaunchAgents` and `~/.claude`.")
	attrs["services"] = list("macOS Mach or XPC services the server may use, such as `com.example.helper`, up to " +
		"64. Apple's own are refused except those Ferentin has reviewed.")
	resp.Schema = schema.Schema{
		MarkdownDescription: "The sandbox a local MCP server runs in on devices: the files and services it may " +
			"use.\n\n" +
			"A server with no setting of its own takes the one of a related approved server that has one, then " +
			"its catalog entry's default. This resource gives the server its own, and destroying it goes back " +
			"to inheriting. Start with `report`, then `enforce`. To limit the network as well, use " +
			"`ferentin_mcp_local_server_network`.\n\n" +
			"Only a server Ferentin starts can be contained; the platform refuses a remote one, or one found " +
			"already running.\n\n" +
			"Needs `mcp:servers:rw`.\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_mcp_local_server_containment.example <tenant_id>/<server_id>\n" +
			"```",
		Attributes: attrs,
	}
}

func (r *MCPLocalServerContainmentResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var mode types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("mode"), &mode)...)
	if resp.Diagnostics.HasError() || mode.ValueString() != localSettingOff {
		return
	}
	for _, attr := range []string{"read", "write", "services"} {
		var s types.Set
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(attr), &s)...)
		if len(s.Elements()) > 0 {
			resp.Diagnostics.AddAttributeError(path.Root(attr), attr+" is not used with mode = \"off\"",
				"Remove "+attr+", or set mode to report or enforce.")
		}
	}
}

func (r *MCPLocalServerContainmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan MCPLocalServerContainmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID, serverID := r.resolveTenant(plan.TenantID), plan.ServerID.ValueString()
	current, err := r.sdk.MCPLocalServers().GetContainment(ctx, tenantID, serverID)
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to read the server's containment setting", err)
		return
	}
	if mode := ownMode(current.OwnMode); mode != localSettingInherit {
		addLocalSettingExists(&resp.Diagnostics, "containment", tenantID, serverID, mode)
		return
	}
	got, err := r.sdk.MCPLocalServers().SetContainment(ctx, tenantID, serverID, localSettingVersion(current.Version), localContainmentToWrite(ctx, plan))
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to contain the server", err)
		return
	}
	plan.TenantID = types.StringValue(tenantID)
	state := localContainmentToModel(plan, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *MCPLocalServerContainmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MCPLocalServerContainmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.TenantID = types.StringValue(r.resolveTenant(state.TenantID))
	got, err := r.sdk.MCPLocalServers().GetContainment(ctx, state.TenantID.ValueString(), state.ServerID.ValueString())
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to read the server's containment setting", err)
		return
	}
	if err != nil || ownMode(got.OwnMode) == localSettingInherit {
		resp.State.RemoveResource(ctx)
		return
	}
	refreshed := localContainmentToModel(state, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPLocalServerContainmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state MCPLocalServerContainmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.TenantID = types.StringValue(r.resolveTenant(state.TenantID))
	version := state.Version.ValueInt64()
	got, err := r.sdk.MCPLocalServers().SetContainment(ctx, plan.TenantID.ValueString(), state.ServerID.ValueString(),
		localSettingVersion(&version), localContainmentToWrite(ctx, plan))
	if err != nil {
		addLocalSettingError(&resp.Diagnostics, "Failed to update the server's containment", err)
		return
	}
	refreshed := localContainmentToModel(plan, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPLocalServerContainmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MCPLocalServerContainmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	version := state.Version.ValueInt64()
	_, err := r.sdk.MCPLocalServers().SetContainment(ctx, r.resolveTenant(state.TenantID), state.ServerID.ValueString(),
		localSettingVersion(&version), adminapi.MCPLocalServerContainmentWrite{Mode: localSettingInherit})
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSDKError(&resp.Diagnostics, "Failed to remove the server's containment setting", err)
	}
}

func (r *MCPLocalServerContainmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importLocalSetting(ctx, req, resp, r.tenantID)
}

func localContainmentToWrite(ctx context.Context, m MCPLocalServerContainmentResourceModel) adminapi.MCPLocalServerContainmentWrite {
	return adminapi.MCPLocalServerContainmentWrite{
		Mode:     gen.LocalMcpContainmentSettingRequestMode(m.Mode.ValueString()),
		Read:     optionalSetToSDK(ctx, m.Read),
		Write:    optionalSetToSDK(ctx, m.Write),
		Services: optionalSetToSDK(ctx, m.Services),
		Reason:   stringPtrOrNil(m.Reason),
	}
}

func localContainmentToModel(prior MCPLocalServerContainmentResourceModel, got *adminapi.MCPLocalServerContainment) MCPLocalServerContainmentResourceModel {
	m := prior
	m.ID = types.StringValue(prior.TenantID.ValueString() + "/" + prior.ServerID.ValueString())
	m.Mode = types.StringValue(ownMode(got.OwnMode))
	m.Read = setFromSDK(got.Read, prior.Read)
	m.Write = setFromSDK(got.Write, prior.Write)
	m.Services = setFromSDK(got.Services, prior.Services)
	m.OverridesServerID = strPtrToTF(got.OverridesServerId)
	m.Version = int64PtrToTF(got.Version)
	m.LastModifiedBy = enumPtrToTF(got.LastModifiedBy)
	m.UpdatedAt = timePtrToTF(got.UpdatedAt)
	m.UpdatedBy = strPtrToTF(got.UpdatedBy)
	return m
}
