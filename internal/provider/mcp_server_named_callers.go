package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Named callers on ferentin_mcp_server (ferentin-platform#3600): only named
// service accounts may call a server whose upstream credential is shared by
// every caller. The platform checks all of this again; these are the rules a
// config can be held to before an apply.

// sharedCredentialStrategies are the strategies the platform accepts
// named_callers_required on (NamedCallerRule.SHARED_CREDENTIAL_STRATEGIES).
var sharedCredentialStrategies = map[string]bool{
	strategyGoogleWif: true,
	"cc_federated":    true,
	"static_bearer":   true,
	"custom_headers":  true,
}

// callerPolicyName is how the platform names the policy a create writes.
const callerPolicyName = "\"Named callers: <server name> (<id prefix>)\" (\"Keyless Google callers: …\" for a " +
	"google_wif server created before named callers covered every strategy)"

type mcpServerNamedCallersValidator struct{}

func (mcpServerNamedCallersValidator) Description(context.Context) string {
	return "named_callers_required = true needs a shared-credential upstream_auth_strategy (google_wif, " +
		"cc_federated, static_bearer, custom_headers) and is never edge-routed; callers need the setting on."
}

func (v mcpServerNamedCallersValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (mcpServerNamedCallersValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var strategy, deploymentMode types.String
	var named types.Bool
	var callers types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("upstream_auth_strategy"), &strategy)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("deployment_mode"), &deploymentMode)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("named_callers_required"), &named)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("callers"), &callers)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !named.IsNull() && !named.IsUnknown() && named.ValueBool() {
		if !strategy.IsUnknown() && !strategy.IsNull() && !sharedCredentialStrategies[strategy.ValueString()] {
			resp.Diagnostics.AddAttributeError(path.Root("named_callers_required"), "Not a shared credential",
				"named_callers_required is only for a server whose upstream credential is shared by every caller: "+
					"upstream_auth_strategy google_wif, cc_federated, static_bearer or custom_headers. A per-user "+
					"strategy already carries each caller's own identity upstream.")
		}
		if !deploymentMode.IsNull() && !deploymentMode.IsUnknown() && deploymentMode.ValueString() == "edge_routed" {
			resp.Diagnostics.AddAttributeError(path.Root("named_callers_required"), "Not on an edge-routed server",
				"Only the cloud gateway checks a server's callers, so named_callers_required is refused on an "+
					"edge-routed server.")
		}
	}

	if isUnsetList(callers) {
		return
	}
	switch {
	case !named.IsNull() && !named.IsUnknown() && !named.ValueBool():
		resp.Diagnostics.AddAttributeError(path.Root("callers"), "Callers without named callers",
			"callers names the service accounts a server admits, so it needs named_callers_required = true.")
	case named.IsNull() && !strategy.IsUnknown() &&
		(strategy.IsNull() || strategy.ValueString() != strategyGoogleWif):
		resp.Diagnostics.AddAttributeError(path.Root("callers"), "Callers without named callers",
			"callers needs named_callers_required = true. Only a google_wif server has it on by default.")
	}
}

// namedCallersOnCreate: a create that turns the setting on must name its
// callers, which the platform writes into the server's own MCP policy. Not
// configured, it is on for google_wif, and on for a replacement of a server
// whose state has it on (the plan then holds that value). A configured value
// unknown until apply is left to the platform.
func namedCallersOnCreate(plan MCPServerResourceModel, configured types.Bool, resp *resource.ModifyPlanResponse) {
	if configured.IsUnknown() {
		return
	}
	on := false
	switch {
	case !configured.IsNull():
		on = configured.ValueBool()
	case !plan.NamedCallersRequired.IsUnknown() && !plan.NamedCallersRequired.IsNull():
		on = plan.NamedCallersRequired.ValueBool()
	case !plan.UpstreamAuthStrategy.IsUnknown() && !plan.UpstreamAuthStrategy.IsNull():
		on = plan.UpstreamAuthStrategy.ValueString() == strategyGoogleWif
	}
	if on && plan.Callers.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("callers"), "Missing callers",
			"A server that admits only named service accounts needs callers at create: the client ids of the "+
				"service accounts (client_credentials agents) it admits. Its upstream credential is shared by every "+
				"caller, so the platform admits only the ones named here. A google_wif server admits only named "+
				"callers unless named_callers_required = false.")
	}
}

// namedCallersOnUpdate plans an unconfigured setting and holds callers to
// create only.
//
// Not configured, the setting is planned true when the config implies it:
// callers are set (the validator refuses callers without it), or the server is
// google_wif (its default). So a server someone turned off in the console
// shows a diff and is turned back on, rather than staying open with an empty
// plan. Anywhere else an unconfigured setting keeps what the server has.
//
// A server that keeps the setting on cannot leave the shared-credential
// strategies or move to the edge: the platform refuses it (400). Turning the
// setting off is an explicit false, which needs policy:rw.
//
// Callers are read at create only. The platform writes them into the server's
// own MCP policy and never returns them, so on an existing server a change
// here would do nothing:
//
//   - A different set from the one in state is refused, naming the policy.
//   - Callers where state has none are accepted only on a server that already
//     admits only named callers (an imported one): they record what its policy
//     says. Anywhere else they would read as setting up the restriction, which
//     an update cannot do, so they are refused with the steps that do.
//
// Order and repeats do not matter: the platform keeps the callers as a set.
// Removing callers from the config changes nothing upstream and is accepted.
func namedCallersOnUpdate(ctx context.Context, state, plan MCPServerResourceModel, configured types.Bool, resp *resource.ModifyPlanResponse) {
	if configured.IsNull() {
		implied := !plan.Callers.IsNull() ||
			(!plan.UpstreamAuthStrategy.IsUnknown() && plan.UpstreamAuthStrategy.ValueString() == strategyGoogleWif)
		if implied && (plan.NamedCallersRequired.IsUnknown() || plan.NamedCallersRequired.IsNull() ||
			!plan.NamedCallersRequired.ValueBool()) {
			plan.NamedCallersRequired = types.BoolValue(true)
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("named_callers_required"), true)...)
			if state.NamedCallersRequired.IsNull() || !state.NamedCallersRequired.ValueBool() {
				// This plan now makes a change the config does not show, after the
				// framework decided which server-set attributes an update moves.
				markServerSetUnknown(ctx, resp)
			}
		}
		if !plan.NamedCallersRequired.IsUnknown() && !plan.NamedCallersRequired.IsNull() &&
			plan.NamedCallersRequired.ValueBool() {
			leavesShared := !plan.UpstreamAuthStrategy.IsUnknown() && !plan.UpstreamAuthStrategy.IsNull() &&
				!sharedCredentialStrategies[plan.UpstreamAuthStrategy.ValueString()]
			toEdge := !plan.DeploymentMode.IsUnknown() && plan.DeploymentMode.ValueString() == "edge_routed"
			if leavesShared || toEdge {
				resp.Diagnostics.AddAttributeError(path.Root("named_callers_required"), "Turn named callers off first",
					"This server admits only named service accounts, which needs a shared-credential "+
						"upstream_auth_strategy (google_wif, cc_federated, static_bearer, custom_headers) and a "+
						"cloud-routed deployment. Set named_callers_required = false (needs policy:rw) to make this "+
						"change, which lets any caller a policy admits use the server.")
			}
		}
	}

	if plan.Callers.IsUnknown() || plan.Callers.IsNull() {
		return
	}
	if !state.Callers.IsNull() && !state.Callers.IsUnknown() {
		if callerSetsDiffer(ctx, state.Callers, plan.Callers) {
			resp.Diagnostics.AddAttributeError(path.Root("callers"), "Callers are set at create only",
				"The platform wrote this server's callers into its own MCP policy, named "+callerPolicyName+
					", and does not read callers again. Change who may call the server by editing that policy "+
					"(import it as a ferentin_mcp_policy to manage it here), then put callers back to its previous "+
					"value. Replacing the server would leave its old policy behind.")
		}
		return
	}
	if !state.NamedCallersRequired.IsNull() && !state.NamedCallersRequired.IsUnknown() &&
		state.NamedCallersRequired.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("callers"), "Callers on an existing server",
		"callers is read at create only, so it cannot restrict an existing server. Grant the server with a "+
			"ferentin_mcp_policy whose criteria name the callers (client_id in [...]), apply that, then set "+
			"named_callers_required = true and leave callers unset. Every enabled, enforcing policy that grants "+
			"the server (deny and report_only ones do not) must name its callers before the setting can be "+
			"turned on.")
}

// serverSetOnUpdate are the attributes every update moves on the platform.
var serverSetOnUpdate = []string{"version", "updated_at", "updated_by", "last_modified_by", "managed_by",
	"managed_by_client_id", "managed_by_module"}

func markServerSetUnknown(ctx context.Context, resp *resource.ModifyPlanResponse) {
	for _, name := range serverSetOnUpdate {
		var v attr.Value
		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(name), &v)...)
		if v == nil {
			continue
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), unknownLike(v))...)
	}
}

func unknownLike(v attr.Value) attr.Value {
	switch v.(type) {
	case types.Int64:
		return types.Int64Unknown()
	case types.Bool:
		return types.BoolUnknown()
	default:
		return types.StringUnknown()
	}
}

func callerSetsDiffer(ctx context.Context, a, b types.List) bool {
	before, after := map[string]bool{}, map[string]bool{}
	for _, c := range stringListToSDK(ctx, a) {
		before[c] = true
	}
	for _, c := range stringListToSDK(ctx, b) {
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
