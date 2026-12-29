package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

const slackWorkspaceScopeNote = "\n\nNeeds `clients:r`, which the built-in `ferentin.iac.operator` role holds. " +
	"Connecting a workspace is an approval in Slack, done in the admin console."

// ---------------------------------------------------------------------------
// ferentin_slack_workspace

type SlackWorkspaceDataSource struct{ endpointListDataSource }

type SlackWorkspaceDataSourceModel struct {
	TenantID    types.String `tfsdk:"tenant_id"`
	ID          types.String `tfsdk:"id"`
	SlackTeamID types.String `tfsdk:"slack_team_id"`
	Name        types.String `tfsdk:"name"`
	Domain      types.String `tfsdk:"domain"`
}

func NewSlackWorkspaceDataSource() datasource.DataSource { return &SlackWorkspaceDataSource{} }

var _ datasource.DataSourceWithConfigure = (*SlackWorkspaceDataSource)(nil)

func (d *SlackWorkspaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_slack_workspace"
}

func (d *SlackWorkspaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Find one Slack workspace connected to the tenant. Its `id` is the `workspace_id` " +
			"that `ferentin_alert_settings` takes.\n\n" +
			"With no filter it returns the only connected workspace. When several are connected, set " +
			"`slack_team_id`, `domain` or `name` to pick one. It fails when none or more than one matches. " +
			"Disconnected workspaces never match." + slackWorkspaceScopeNote,
		Attributes: map[string]schema.Attribute{
			"tenant_id": schema.StringAttribute{Optional: true,
				MarkdownDescription: "Tenant to look in. Defaults to the provider's."},
			"id": schema.StringAttribute{Computed: true,
				MarkdownDescription: "UUID of the connection. Refer to this attribute instead of copying the value."},
			"slack_team_id": schema.StringAttribute{Optional: true, Computed: true,
				MarkdownDescription: "Slack's own id for the workspace, such as `T0123ABCD`. It survives a rename."},
			"name": schema.StringAttribute{Optional: true, Computed: true,
				MarkdownDescription: "The workspace's name in Slack, matched exactly."},
			"domain": schema.StringAttribute{Optional: true, Computed: true,
				MarkdownDescription: "The workspace's subdomain: `acme` for `acme.slack.com`. Null for a workspace " +
					"connected before Ferentin recorded it."},
		},
	}
}

func (d *SlackWorkspaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SlackWorkspaceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := d.sdk.SlackWorkspaces().List(ctx, dpCatalogTenant(data.TenantID, d.tenantID))
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to read the Slack workspaces", err)
		return
	}
	var connected, matches []adminapi.SlackWorkspace
	for _, w := range all {
		if !slackConnected(w) {
			continue
		}
		connected = append(connected, w)
		if matchesFilter(data.SlackTeamID, w.SlackTeamId) && matchesFilter(data.Name, w.SlackTeamName) &&
			matchesFilter(data.Domain, w.SlackTeamDomain) {
			matches = append(matches, w)
		}
	}
	switch {
	case len(connected) == 0:
		resp.Diagnostics.AddError("No Slack workspace is connected",
			"Connect one in the admin console first. A person has to approve it in Slack, so Terraform cannot.")
		return
	case len(matches) == 0:
		resp.Diagnostics.AddError("No connected Slack workspace matches",
			"Connected: "+describeSlackWorkspaces(connected)+".")
		return
	case len(matches) > 1:
		resp.Diagnostics.AddError("More than one Slack workspace matches",
			"Set `slack_team_id` to pick one of: "+describeSlackWorkspaces(matches)+".")
		return
	}
	w := matches[0]
	data.ID, data.SlackTeamID = uuidPtrToTF(w.Id), strPtrToTF(w.SlackTeamId)
	data.Name, data.Domain = strPtrToTF(w.SlackTeamName), strPtrToTF(w.SlackTeamDomain)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// ---------------------------------------------------------------------------
// ferentin_slack_workspaces

type SlackWorkspacesDataSource struct{ endpointListDataSource }

type SlackWorkspacesDataSourceModel struct {
	TenantID   types.String             `tfsdk:"tenant_id"`
	Workspaces []SlackWorkspaceListItem `tfsdk:"workspaces"`
}

type SlackWorkspaceListItem struct {
	ID          types.String `tfsdk:"id"`
	SlackTeamID types.String `tfsdk:"slack_team_id"`
	Name        types.String `tfsdk:"name"`
	Domain      types.String `tfsdk:"domain"`
	Connected   types.Bool   `tfsdk:"connected"`
	ConnectedAt types.String `tfsdk:"connected_at"`
}

func NewSlackWorkspacesDataSource() datasource.DataSource { return &SlackWorkspacesDataSource{} }

var _ datasource.DataSourceWithConfigure = (*SlackWorkspacesDataSource)(nil)

func (d *SlackWorkspacesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_slack_workspaces"
}

func (d *SlackWorkspacesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "List the Slack workspaces connected to the tenant, sorted by name. Disconnected ones " +
			"are listed too, with `connected = false`. To look up one, use `ferentin_slack_workspace`." +
			slackWorkspaceScopeNote,
		Attributes: map[string]schema.Attribute{
			"tenant_id": schema.StringAttribute{Optional: true,
				MarkdownDescription: "Tenant to list. Defaults to the provider's."},
			"workspaces": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{Computed: true,
						MarkdownDescription: "UUID of the connection: the `workspace_id` that `ferentin_alert_settings` takes."},
					"slack_team_id": schema.StringAttribute{Computed: true,
						MarkdownDescription: "Slack's own id for the workspace."},
					"name": schema.StringAttribute{Computed: true},
					"domain": schema.StringAttribute{Computed: true,
						MarkdownDescription: "The workspace's subdomain on `slack.com`."},
					"connected": schema.BoolAttribute{Computed: true,
						MarkdownDescription: "`false` once it was disconnected. Alerts cannot go to it then."},
					"connected_at": schema.StringAttribute{Computed: true,
						MarkdownDescription: "RFC 3339 timestamp of when it was connected."},
				}},
			},
		},
	}
}

func (d *SlackWorkspacesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SlackWorkspacesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := d.sdk.SlackWorkspaces().List(ctx, dpCatalogTenant(data.TenantID, d.tenantID))
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to list the Slack workspaces", err)
		return
	}
	data.Workspaces = make([]SlackWorkspaceListItem, 0, len(all))
	for _, w := range all {
		data.Workspaces = append(data.Workspaces, SlackWorkspaceListItem{
			ID: uuidPtrToTF(w.Id), SlackTeamID: strPtrToTF(w.SlackTeamId), Name: strPtrToTF(w.SlackTeamName),
			Domain: strPtrToTF(w.SlackTeamDomain), Connected: types.BoolValue(slackConnected(w)),
			ConnectedAt: timePtrToTF(w.InstalledAt),
		})
	}
	sort.SliceStable(data.Workspaces, func(i, j int) bool {
		a, b := data.Workspaces[i], data.Workspaces[j]
		if a.Name.ValueString() != b.Name.ValueString() {
			return a.Name.ValueString() < b.Name.ValueString()
		}
		return a.ID.ValueString() < b.ID.ValueString()
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func slackConnected(w adminapi.SlackWorkspace) bool { return w.Enabled != nil && *w.Enabled }

// matchesFilter reports whether got passes an optional filter: one not set
// passes everything.
func matchesFilter(want types.String, got *string) bool {
	return want.IsNull() || (got != nil && *got == want.ValueString())
}

func describeSlackWorkspaces(ws []adminapi.SlackWorkspace) string {
	names := make([]string, 0, len(ws))
	for _, w := range ws {
		names = append(names, fmt.Sprintf("%s (%s)",
			strPtrToTF(w.SlackTeamName).ValueString(), strPtrToTF(w.SlackTeamId).ValueString()))
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}
