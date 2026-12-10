package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// Two data sources run the platform's keyless Google tests
// (ferentin-platform#3589) and expose the typed result:
//
//   - ferentin_gcp_workload_identity_test: the identity's whole chain for its
//     scope ceiling. A pass resumes the servers a privileged change paused.
//   - ferentin_mcp_server_google_wif_test: one server against its identity and
//     catalog card, for the server's own scopes. Attaching an identity to a
//     server pauses the server until this passes.
//
// Both are actions with an effect (a pass resumes servers), modelled as data
// sources like ferentin_workload_oauth_client_test so that `depends_on` can
// order them after the Google Cloud resources they need. Each read runs the
// test again and mints a Google token, which is never returned. A failed test
// is a result, not an error: assert on `ok` with a postcondition.

// googleWifTestModel is the result both data sources expose.
type googleWifTestModel struct {
	Ok             types.Bool   `tfsdk:"ok"`
	Mode           types.String `tfsdk:"mode"`
	TestedVersion  types.Int64  `tfsdk:"tested_version"`
	ServersResumed types.Bool   `tfsdk:"servers_resumed"`
	Scopes         types.List   `tfsdk:"scopes"`
	Issuer         types.String `tfsdk:"issuer"`
	Kid            types.String `tfsdk:"kid"`
	FailedHop      types.String `tfsdk:"failed_hop"`
	FailureKind    types.String `tfsdk:"failure_kind"`
	ErrorCode      types.String `tfsdk:"error_code"`
	Error          types.String `tfsdk:"error"`
	HopDurationsMs types.Map    `tfsdk:"hop_durations_ms"`
	Warnings       types.List   `tfsdk:"warnings"`
}

func googleWifTestResultAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"ok": schema.BoolAttribute{Computed: true, MarkdownDescription: "True when Google issued an access token. " +
			"Assert on it with a `postcondition`."},
		"mode": schema.StringAttribute{Computed: true, MarkdownDescription: "The identity's mode."},
		"tested_version": schema.Int64Attribute{Computed: true, MarkdownDescription: "The identity's " +
			"`config_version` the test ran against."},
		"servers_resumed": schema.BoolAttribute{Computed: true, MarkdownDescription: "True when this pass made " +
			"paused servers usable again."},
		"scopes":       schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "The scopes requested."},
		"issuer":       schema.StringAttribute{Computed: true, MarkdownDescription: "The issuer the assertion was signed as. Must equal the pool provider's issuer URI."},
		"kid":          schema.StringAttribute{Computed: true, MarkdownDescription: "The key the assertion was signed with."},
		"failed_hop":   schema.StringAttribute{Computed: true, MarkdownDescription: "The failing step: `wif_assertion` (Ferentin's signer), `google_sts`, `google_iam` or `google_token` (domain delegation)."},
		"failure_kind": schema.StringAttribute{Computed: true, MarkdownDescription: "`refused`, `rate_limited`, `unavailable`, `malformed` or `stale` (the identity changed while the test ran)."},
		"error_code":   schema.StringAttribute{Computed: true, MarkdownDescription: "Google's error code, or the signer's reason."},
		"error":        schema.StringAttribute{Computed: true, MarkdownDescription: "What failed."},
		"hop_durations_ms": schema.MapAttribute{Computed: true, ElementType: types.Int64Type,
			MarkdownDescription: "Milliseconds per step that ran."},
		"warnings": schema.ListAttribute{Computed: true, ElementType: types.StringType,
			MarkdownDescription: "Problems that did not stop the test."},
	}
}

func googleWifTestToModel(r *adminapi.GCPWorkloadIdentityTestResult) googleWifTestModel {
	m := googleWifTestModel{
		Ok:             boolPtrOrDefault(r.Ok),
		Mode:           enumPtrToTF(r.Mode),
		TestedVersion:  int64PtrToTF(r.TestedVersion),
		ServersResumed: boolPtrOrDefault(r.ServersResumed),
		Scopes:         stringSliceToList(r.Scopes),
		Issuer:         strPtrToTF(r.Issuer),
		Kid:            strPtrToTF(r.Kid),
		FailedHop:      enumPtrToTF(r.FailedHop),
		FailureKind:    strPtrToTF(r.FailureKind),
		ErrorCode:      strPtrToTF(r.ErrorCode),
		Error:          strPtrToTF(r.Error),
		Warnings:       stringSliceToList(r.Warnings),
	}
	if m.Ok.IsNull() {
		m.Ok = types.BoolValue(false)
	}
	if r.HopDurationsMs != nil {
		elems := make(map[string]attr.Value, len(*r.HopDurationsMs))
		for k, v := range *r.HopDurationsMs {
			elems[k] = types.Int64Value(v)
		}
		m.HopDurationsMs, _ = types.MapValue(types.Int64Type, elems)
	} else {
		m.HopDurationsMs = types.MapNull(types.Int64Type)
	}
	return m
}

// ---------------------------------------------------------------- identity

type GCPWorkloadIdentityTestDataSource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type GCPWorkloadIdentityTestDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	TenantID   types.String `tfsdk:"tenant_id"`
	IdentityID types.String `tfsdk:"identity_id"`
	googleWifTestModel
}

func NewGCPWorkloadIdentityTestDataSource() datasource.DataSource {
	return &GCPWorkloadIdentityTestDataSource{}
}

var (
	_ datasource.DataSource              = (*GCPWorkloadIdentityTestDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GCPWorkloadIdentityTestDataSource)(nil)
)

func (d *GCPWorkloadIdentityTestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gcp_workload_identity_test"
}

func (d *GCPWorkloadIdentityTestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.sdk, d.tenantID = configureDataSource(req, resp)
}

func (d *GCPWorkloadIdentityTestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := googleWifTestResultAttributes()
	attrs["id"] = schema.StringAttribute{Computed: true}
	attrs["tenant_id"] = schema.StringAttribute{Optional: true, Computed: true,
		MarkdownDescription: "Tenant UUID. Defaults to the provider-level `tenant_id`."}
	attrs["identity_id"] = schema.StringAttribute{Required: true,
		MarkdownDescription: "The identity to test: `ferentin_gcp_workload_identity.<name>.identity_id`."}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Tests a `ferentin_gcp_workload_identity`: Ferentin signs an assertion, Google's STS " +
			"exchanges it, IAM Credentials acts as the service account and, in `domain_delegation` mode, Google's " +
			"token endpoint issues a token for the Workspace user, for the identity's whole scope ceiling. The " +
			"result names the failing step. A pass resumes the servers a privileged change paused.\n\n" +
			"Each read runs the test again. Put `depends_on` on the Google Cloud resources the identity needs, so " +
			"it runs after them, and assert on `ok` with a `postcondition`. A failed test is a result, not an " +
			"error. No token is returned.",
		Attributes: attrs,
	}
}

func (d *GCPWorkloadIdentityTestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m GCPWorkloadIdentityTestDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := m.TenantID.ValueString()
	if tenantID == "" {
		tenantID = d.tenantID
	}
	out, err := d.sdk.GCPWorkloadIdentities().Test(ctx, tenantID, m.IdentityID.ValueString())
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to test Google workload identity", err)
		return
	}
	m.TenantID = types.StringValue(tenantID)
	m.ID = types.StringValue(tenantID + "/" + m.IdentityID.ValueString())
	m.googleWifTestModel = googleWifTestToModel(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------- server

type MCPServerGoogleWifTestDataSource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

type MCPServerGoogleWifTestDataSourceModel struct {
	ID       types.String `tfsdk:"id"`
	TenantID types.String `tfsdk:"tenant_id"`
	ServerID types.String `tfsdk:"server_id"`
	googleWifTestModel
}

func NewMCPServerGoogleWifTestDataSource() datasource.DataSource {
	return &MCPServerGoogleWifTestDataSource{}
}

var (
	_ datasource.DataSource              = (*MCPServerGoogleWifTestDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*MCPServerGoogleWifTestDataSource)(nil)
)

func (d *MCPServerGoogleWifTestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_server_google_wif_test"
}

func (d *MCPServerGoogleWifTestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.sdk, d.tenantID = configureDataSource(req, resp)
}

func (d *MCPServerGoogleWifTestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := googleWifTestResultAttributes()
	attrs["id"] = schema.StringAttribute{Computed: true}
	attrs["tenant_id"] = schema.StringAttribute{Optional: true, Computed: true,
		MarkdownDescription: "Tenant UUID. Defaults to the provider-level `tenant_id`."}
	attrs["server_id"] = schema.StringAttribute{Required: true,
		MarkdownDescription: "The server to test: `ferentin_mcp_server.<name>.server_id`."}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Tests an `ferentin_mcp_server` with `upstream_auth_strategy = \"google_wif\"`: checks " +
			"it against its Google identity and catalog card, then mints a Google token for the server's scopes " +
			"and names the failing step. Attaching or switching a server's identity pauses the server; a pass " +
			"resumes it, so a new keyless server serves no call until this has passed once.\n\n" +
			"The test proves the token chain, not access to data: it ends at the token, not at a tool call. Each " +
			"read runs the test again. Assert on `ok` with a `postcondition`; a failed test is a result, not an " +
			"error. No token is returned.",
		Attributes: attrs,
	}
}

func (d *MCPServerGoogleWifTestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m MCPServerGoogleWifTestDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := m.TenantID.ValueString()
	if tenantID == "" {
		tenantID = d.tenantID
	}
	out, err := d.sdk.MCPServers().GoogleWifTest(ctx, tenantID, m.ServerID.ValueString())
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to test the MCP server's keyless Google access", err)
		return
	}
	m.TenantID = types.StringValue(tenantID)
	m.ID = types.StringValue(tenantID + "/" + m.ServerID.ValueString())
	m.googleWifTestModel = googleWifTestToModel(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func configureDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) (*adminapi.SDKClient, string) {
	if req.ProviderData == nil {
		return nil, ""
	}
	pd, ok := req.ProviderData.(ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected ProviderData, got %T", req.ProviderData))
		return nil, ""
	}
	return pd.SDK, pd.TenantID
}
