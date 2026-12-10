package provider

import (
	"context"
	"net/url"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// Keyless Google access on ferentin_mcp_server (ferentin-platform#3589).
// The platform checks all of this again; these are the rules a config can be
// held to before an apply, so a mistake is a plan error that names the fix.

const strategyGoogleWif = "google_wif"

// googleAPIHost is the platform's own rule for a google_wif endpoint host
// (GoogleWifServerRules.GOOGLE_HOST). The platform also requires the card's
// exact URL, which only it knows.
var googleAPIHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+googleapis\.com$`)

type mcpServerGoogleWifValidator struct{}

func (mcpServerGoogleWifValidator) Description(context.Context) string {
	return "upstream_auth_strategy = \"google_wif\" needs gcp_workload_identity_id and google_wif_callers, an " +
		"https://*.googleapis.com endpoint and agent mode, and is never edge-routed; the two Google attributes " +
		"need that strategy."
}

func (v mcpServerGoogleWifValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (mcpServerGoogleWifValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var strategy, identity, endpoint, deploymentMode, authMode types.String
	var callers types.List
	for _, a := range []struct {
		name string
		into any
	}{
		{"upstream_auth_strategy", &strategy},
		{"gcp_workload_identity_id", &identity},
		{"google_wif_callers", &callers},
		{"endpoint", &endpoint},
		{"deployment_mode", &deploymentMode},
		{"auth_mode", &authMode},
	} {
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.name), a.into)...)
	}
	if resp.Diagnostics.HasError() || strategy.IsUnknown() {
		return
	}

	if strategy.IsNull() || strategy.ValueString() != strategyGoogleWif {
		if !isUnsetString(identity) {
			resp.Diagnostics.AddAttributeError(path.Root("gcp_workload_identity_id"), "Google identity without google_wif",
				"gcp_workload_identity_id is only for upstream_auth_strategy = \"google_wif\".")
		}
		if !isUnsetList(callers) {
			resp.Diagnostics.AddAttributeError(path.Root("google_wif_callers"), "Callers without google_wif",
				"google_wif_callers is only for upstream_auth_strategy = \"google_wif\".")
		}
		return
	}

	if identity.IsNull() || (!identity.IsUnknown() && identity.ValueString() == "") {
		resp.Diagnostics.AddAttributeError(path.Root("gcp_workload_identity_id"), "Missing Google identity",
			"upstream_auth_strategy = \"google_wif\" needs gcp_workload_identity_id: the identity_id of a "+
				"ferentin_gcp_workload_identity that lists this server's catalog provider.")
	}
	if callers.IsNull() || (!callers.IsUnknown() && len(callers.Elements()) == 0) {
		resp.Diagnostics.AddAttributeError(path.Root("google_wif_callers"), "Missing callers",
			"upstream_auth_strategy = \"google_wif\" needs google_wif_callers: the client ids of the service "+
				"accounts (client_credentials agents) this server admits. The Google token is shared by every "+
				"caller, so the platform admits only the ones named here.")
	}
	if !deploymentMode.IsNull() && !deploymentMode.IsUnknown() && deploymentMode.ValueString() == "edge_routed" {
		resp.Diagnostics.AddAttributeError(path.Root("deployment_mode"), "google_wif is never edge-routed",
			"A google_wif server is reached through the cloud gateway only. Remove deployment_mode, or set it to \"public\".")
	}
	if !authMode.IsNull() && !authMode.IsUnknown() && authMode.ValueString() != "agent" {
		resp.Diagnostics.AddAttributeError(path.Root("auth_mode"), "google_wif is agent mode",
			"A google_wif server uses one shared Google identity, which is agent mode. Remove auth_mode, or set it to \"agent\".")
	}
	if !endpoint.IsNull() && !endpoint.IsUnknown() {
		u, err := url.Parse(endpoint.ValueString())
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !googleAPIHost.MatchString(u.Hostname()) {
			resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Not a Google MCP endpoint",
				"A google_wif server's endpoint must be its catalog card's own https://*.googleapis.com URL, for "+
					"example https://drivemcp.googleapis.com/mcp/v1 for Google Drive. The Google token goes nowhere else.")
		}
	}
}

// ModifyPlan handles the two google_wif changes the platform cannot make in
// place:
//
//   - Moving an existing server onto google_wif. The platform refuses it,
//     because the caller policy is written only at create; the plan replaces
//     the server instead.
//   - Changing google_wif_callers. The callers live in the server's own MCP
//     policy after create, and the API never returns them, so a change here
//     would do nothing. The plan refuses it and names the policy to edit.
func (r *MCPServerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if googleWifMoveNeedsReplace(state.UpstreamAuthStrategy, plan.UpstreamAuthStrategy) {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("upstream_auth_strategy"))
		return
	}
	// A replacement goes through create, which reads the callers. The
	// framework does not pass attribute-level replacements in here, so check
	// the attributes that force one.
	if replacedByAttribute(state.ProviderID, plan.ProviderID) || replacedByAttribute(state.TenantID, plan.TenantID) {
		return
	}
	if googleWifCallersRefused(ctx, plan.UpstreamAuthStrategy, state.GoogleWifCallers, plan.GoogleWifCallers) {
		resp.Diagnostics.AddAttributeError(path.Root("google_wif_callers"), "Callers are set at create only",
			"The platform wrote this server's callers into its own MCP policy, named \"Keyless Google callers: "+
				"<server name> (<id prefix>)\", and does not read google_wif_callers again. Change who may call the "+
				"server by editing that policy (import it as a ferentin_mcp_policy to manage it here), then put "+
				"google_wif_callers back to its previous value. Replacing the server would leave its old policy behind.")
	}
}

// googleWifMoveNeedsReplace: an existing server is moving onto google_wif.
func googleWifMoveNeedsReplace(state, plan types.String) bool {
	if plan.IsUnknown() || plan.IsNull() || plan.ValueString() != strategyGoogleWif {
		return false
	}
	return state.IsNull() || state.ValueString() != strategyGoogleWif
}

// googleWifCallersRefused: the server stays google_wif, state holds callers
// from a create, and the plan names a different set. State with no callers (an
// imported server, or one created before this attribute) takes the configured
// value without a change upstream. Moving off google_wif drops them, which the
// platform allows in place. Order and repeats do not matter: the platform
// keeps the callers as a set.
func googleWifCallersRefused(ctx context.Context, planStrategy types.String, state, plan types.List) bool {
	if planStrategy.IsUnknown() || planStrategy.IsNull() || planStrategy.ValueString() != strategyGoogleWif {
		return false
	}
	if state.IsNull() || state.IsUnknown() || plan.IsUnknown() {
		return false
	}
	before, after := map[string]bool{}, map[string]bool{}
	for _, c := range stringListToSDK(ctx, state) {
		before[c] = true
	}
	for _, c := range stringListToSDK(ctx, plan) {
		after[c] = true
	}
	if len(before) != len(after) {
		return true
	}
	for c := range after {
		if !before[c] {
			return true
		}
	}
	return false
}

func replacedByAttribute(state, plan types.String) bool {
	return !plan.IsUnknown() && !state.IsNull() && !plan.IsNull() && state.ValueString() != plan.ValueString()
}

// omitUnchangedGoogleWifFields leaves out of a google_wif server's PATCH the
// fields the platform's google_wif rules read, when they are unchanged. Any of
// them in the body makes the platform re-validate the server against its
// identity, so a rename or disable would fail once the identity stops allowing
// the server, which the platform means to keep possible. Omitting an unchanged
// field is the same request under PATCH.
func omitUnchangedGoogleWifFields(body *adminapi.MCPServerUpdate, state, plan MCPServerResourceModel) {
	if state.UpstreamAuthStrategy.ValueString() != strategyGoogleWif ||
		plan.UpstreamAuthStrategy.ValueString() != strategyGoogleWif {
		return
	}
	if plan.Endpoint.Equal(state.Endpoint) {
		body.Endpoint = nil
	}
	if plan.GcpWorkloadIdentityID.Equal(state.GcpWorkloadIdentityID) {
		body.GcpWorkloadIdentityId = nil
	}
	if plan.UpstreamScopesOverride.Equal(state.UpstreamScopesOverride) {
		body.UpstreamScopesOverride = nil
	}
	if plan.AuthMode.Equal(state.AuthMode) {
		body.AuthMode = nil
	}
	if plan.DeploymentMode.Equal(state.DeploymentMode) {
		body.DeploymentMode = nil
	}
	if plan.UpstreamAuthStrategy.Equal(state.UpstreamAuthStrategy) {
		body.UpstreamAuthStrategy = nil
	}
}
