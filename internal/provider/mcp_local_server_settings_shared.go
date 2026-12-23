package provider

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// What ferentin_mcp_local_server_network and
// ferentin_mcp_local_server_containment share. Each is a setting ON a local MCP
// server, not a row of its own: it always reads, mode `inherit` means the
// server has none, and there is no DELETE. So for both:
//
//   - The resource exists while the server's OWN mode is not `inherit`. What
//     the server inherits is not this resource's, and is never read into it.
//   - Create refuses a server that already has its own setting, which an
//     import takes over instead.
//   - Destroy writes `inherit`.

const (
	localSettingInherit = "inherit"
	localSettingOff     = "off"
)

// localSettingAttributes are the attributes both have.
func localSettingAttributes(modeDoc string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, MarkdownDescription: "`<tenant_id>/<server_id>`.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"tenant_id": tenantIDAttribute(),
		"server_id": schema.StringAttribute{
			MarkdownDescription: "UUID of the local MCP server (`ferentin_mcp_local_server.<name>.server_id`). " +
				"Changing it replaces the resource.",
			Required:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			Validators:    []validator.String{stringvalidator.RegexMatches(uuidPattern, "must be a lower-case UUID")},
		},
		"mode": schema.StringAttribute{
			MarkdownDescription: modeDoc,
			Required:            true,
			Validators:          []validator.String{stringvalidator.OneOf(localSettingOff, "report", "enforce")},
		},
		"reason": schema.StringAttribute{
			MarkdownDescription: "Note recorded in the audit log with each write. Not read back.",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtMost(500)},
		},
		"overrides_server_id": schema.StringAttribute{
			MarkdownDescription: "The approved server whose setting this one overrides, when the server would " +
				"otherwise have inherited it. With `mode = \"off\"`, that server is held and this one is not.",
			Computed: true,
		},
		"version": schema.Int64Attribute{
			MarkdownDescription: "Version of the setting, sent as `If-Match` so a concurrent console edit is " +
				"rejected with 412 rather than overwritten.",
			Computed: true,
		},
		"last_modified_by": schema.StringAttribute{Computed: true,
			MarkdownDescription: "How the setting was last written: `iac`, `console`, `cli`, `system` or `unknown`."},
		"updated_at": schema.StringAttribute{Computed: true},
		"updated_by": schema.StringAttribute{Computed: true},
	}
}

func importLocalSetting(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, defaultTenant string) {
	tenantID, id, diags := parseTenantScopedImportID(req.ID, defaultTenant, "server")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenantID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tenantID+"/"+id)...)
}

// addLocalSettingExists is Create's refusal of a server that has its own
// setting already.
func addLocalSettingExists(diags *diag.Diagnostics, kind, tenantID, serverID, mode string) {
	diags.AddAttributeError(path.Root("server_id"),
		fmt.Sprintf("This local MCP server already has a %s setting", kind),
		fmt.Sprintf("Its mode is %q. Import it to manage it here:\n\n  terraform import <address> %s/%s",
			mode, tenantID, serverID))
}

// addLocalSettingError explains the refusal both PUTs share: 404, a server the
// tenant does not have. Everything else is addSDKError's.
func addLocalSettingError(diags *diag.Diagnostics, op string, err error) {
	if errors.Is(err, adminapi.ErrNotFound) {
		diags.AddAttributeError(path.Root("server_id"), op+" — no such local MCP server", err.Error())
		return
	}
	addSDKError(diags, op, err)
}

func localSettingVersion(v *int64) string {
	if v == nil {
		return "0"
	}
	return strconv.FormatInt(*v, 10)
}

func ownMode[T ~string](m *T) string {
	if m == nil || *m == "" {
		return localSettingInherit
	}
	return string(*m)
}

// optionalSetToSDK is the wire form of a set the PUT takes: nil when the config leaves
// it out, and an empty list, which means something else, when it is empty.
func optionalSetToSDK(ctx context.Context, s types.Set) *[]*string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	vals := sortedSetStrings(ctx, s)
	out := make([]*string, 0, len(vals))
	for i := range vals {
		out = append(out, &vals[i])
	}
	return &out
}

// setFromSDK reads a list back. The platform returns [] both for an empty list
// and for one that was never sent, so an empty answer keeps the prior value's
// spelling of nothing.
func setFromSDK(got *[]string, prior types.Set) types.Set {
	if got == nil || len(*got) == 0 {
		if prior.IsNull() || prior.IsUnknown() {
			return types.SetNull(types.StringType)
		}
		return stringSetValue(&[]string{})
	}
	return stringSetValue(got)
}
