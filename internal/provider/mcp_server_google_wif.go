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
	return "upstream_auth_strategy = \"google_wif\" needs gcp_workload_identity_id, an " +
		"https://*.googleapis.com endpoint and agent mode, and is never edge-routed; gcp_workload_identity_id " +
		"needs that strategy."
}

func (v mcpServerGoogleWifValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (mcpServerGoogleWifValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var strategy, identity, endpoint, deploymentMode, authMode types.String
	for _, a := range []struct {
		name string
		into any
	}{
		{"upstream_auth_strategy", &strategy},
		{"gcp_workload_identity_id", &identity},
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
		return
	}

	if identity.IsNull() || (!identity.IsUnknown() && identity.ValueString() == "") {
		resp.Diagnostics.AddAttributeError(path.Root("gcp_workload_identity_id"), "Missing Google identity",
			"upstream_auth_strategy = \"google_wif\" needs gcp_workload_identity_id: the identity_id of a "+
				"ferentin_gcp_workload_identity that lists this server's catalog provider.")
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

// ModifyPlan handles the changes the platform cannot make in place:
//
//   - Moving an existing server onto google_wif. The platform refuses it,
//     because the caller policy is written only at create; the plan replaces
//     the server instead.
//   - named_callers_required and callers (namedCallersOnCreate,
//     namedCallersOnUpdate): callers are read at create only, and an unset
//     setting is planned from what the config implies.
func (r *MCPServerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var configured types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("named_callers_required"), &configured)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if req.State.Raw.IsNull() {
		namedCallersOnCreate(plan, configured, resp)
		return
	}
	var state MCPServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A replacement goes through create, which reads the callers. These two
	// calls are a security guard, not a repeat of the create path: Terraform
	// re-plans a replacement with no prior state, where an unconfigured
	// setting is unknown and a static_bearer or cc_federated server would
	// default to admitting any caller. Only this pass still holds the state's
	// true and so refuses a replacement that names no callers.
	if googleWifMoveNeedsReplace(state.UpstreamAuthStrategy, plan.UpstreamAuthStrategy) {
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("upstream_auth_strategy"))
		namedCallersOnCreate(plan, configured, resp)
		return
	}
	// The framework does not pass attribute-level replacements in here, so
	// check the attributes that force one.
	if replacedByAttribute(state.ProviderID, plan.ProviderID) || replacedByAttribute(state.TenantID, plan.TenantID) {
		namedCallersOnCreate(plan, configured, resp)
		return
	}
	namedCallersOnUpdate(ctx, state, plan, configured, resp)
}

// googleWifMoveNeedsReplace: an existing server is moving onto google_wif.
func googleWifMoveNeedsReplace(state, plan types.String) bool {
	if plan.IsUnknown() || plan.IsNull() || plan.ValueString() != strategyGoogleWif {
		return false
	}
	return state.IsNull() || state.ValueString() != strategyGoogleWif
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
