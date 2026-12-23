package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// ManagedSkillAssignmentResource is the `ferentin_managed_skill_assignment`
// resource: which device groups get a managed skill (ferentin-platform#3741).
// The PUT replaces the whole assignment and carries no version, so the last
// writer wins; there is no single read, so Read finds the row in the list.
type ManagedSkillAssignmentResource struct{ tenantResource }

type ManagedSkillAssignmentResourceModel struct {
	ID             types.String `tfsdk:"id"`
	TenantID       types.String `tfsdk:"tenant_id"`
	AssignmentID   types.String `tfsdk:"assignment_id"`
	SkillID        types.String `tfsdk:"skill_id"`
	VersionID      types.String `tfsdk:"version_id"`
	Mode           types.String `tfsdk:"mode"`
	Agents         types.Set    `tfsdk:"agents"`
	DeviceGroupIDs types.Set    `tfsdk:"device_group_ids"`

	ResolvedVersionID     types.String `tfsdk:"resolved_version_id"`
	ResolvedVersionNumber types.Int64  `tfsdk:"resolved_version_number"`
	CreatedAt             types.String `tfsdk:"created_at"`
	CreatedBy             types.String `tfsdk:"created_by"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
	UpdatedBy             types.String `tfsdk:"updated_by"`
}

func NewManagedSkillAssignmentResource() resource.Resource { return &ManagedSkillAssignmentResource{} }

var (
	_ resource.ResourceWithConfigure   = (*ManagedSkillAssignmentResource)(nil)
	_ resource.ResourceWithImportState = (*ManagedSkillAssignmentResource)(nil)
)

func (r *ManagedSkillAssignmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_skill_assignment"
}

func (r *ManagedSkillAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	uuid := stringvalidator.RegexMatches(uuidPattern, "must be a lower-case UUID")
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sends a managed skill to device groups: the endpoint installs it into the named " +
			"agents on every device in them, and removes it when the assignment goes.\n\n" +
			"Leave `version_id` out to follow the latest approved version, so that approving a new version in " +
			"the console is what rolls it out. Until the skill has an approved version, the assignment exists " +
			"and sends nothing (`resolved_version_id` is null).\n\n" +
			"Needs `skills:r` and `skills:distribute`." + managedSkillsScopeNote + "\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_managed_skill_assignment.example <tenant_id>/<skill_id>/<assignment_id>\n" +
			"```",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep,
				MarkdownDescription: "`<tenant_id>/<skill_id>/<assignment_id>`."},
			"tenant_id":     tenantIDAttribute(),
			"assignment_id": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"skill_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the skill, `ferentin_managed_skill.<name>.skill_id`. Changing it " +
					"replaces the assignment.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{uuid},
			},
			"version_id": schema.StringAttribute{
				MarkdownDescription: "UUID of an **approved** version to stay on. Leave it out to follow the " +
					"latest approved version.\n\n" +
					"~> Do not set it to `ferentin_managed_skill.<name>.version_id`: a version Terraform has just " +
					"uploaded is a draft, and the platform refuses to assign one. Pin a version that is already " +
					"approved, from `data.ferentin_managed_skill_versions`. Revoking a pinned version deletes " +
					"the assignment.",
				Optional:   true,
				Validators: []validator.String{uuid},
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "`required` (default) installs the skill and keeps it installed. `off` keeps " +
					"the assignment and installs nothing.",
				Optional: true, Computed: true,
				Default:    stringdefault.StaticString("required"),
				Validators: []validator.String{stringvalidator.OneOf("required", "off")},
			},
			"agents": schema.SetAttribute{
				MarkdownDescription: "The AI agents to install it into: `claude_code`, `codex`.",
				Required:            true, ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf("claude_code", "codex")),
				},
			},
			"device_group_ids": schema.SetAttribute{
				MarkdownDescription: "UUIDs of the device groups, 1 to 256 (`ferentin_device_group.<name>.group_id`). " +
					"A group can be in only one assignment of a skill.",
				Required: true, ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 256),
					setvalidator.ValueStringsAre(uuid),
				},
			},
			"resolved_version_id": schema.StringAttribute{
				MarkdownDescription: "The version devices are sent now: the pinned one, or the latest approved. " +
					"Null when there is none.",
				Computed: true,
			},
			"resolved_version_number": schema.Int64Attribute{Computed: true},
			"created_at":              schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"created_by":              schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"updated_at":              schema.StringAttribute{Computed: true},
			"updated_by":              schema.StringAttribute{Computed: true},
		},
	}
}

func (r *ManagedSkillAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ManagedSkillAssignmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, ok := skillAssignmentToWrite(ctx, plan, &resp.Diagnostics)
	if !ok {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)
	got, err := r.sdk.ManagedSkills().CreateAssignment(ctx, tenantID, plan.SkillID.ValueString(), body)
	if err != nil {
		addSkillAssignmentError(&resp.Diagnostics, "Failed to assign managed skill", err)
		return
	}
	state := skillAssignmentToModel(tenantID, plan.SkillID.ValueString(), got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ManagedSkillAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ManagedSkillAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID, skillID := r.resolveTenant(state.TenantID), state.SkillID.ValueString()
	list, err := r.sdk.ManagedSkills().ListAssignments(ctx, tenantID, skillID)
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSkillsError(&resp.Diagnostics, "Failed to read managed skill assignment", "skills:r", err)
		return
	}
	for i := range list {
		if list[i].Id != nil && list[i].Id.String() == state.AssignmentID.ValueString() {
			refreshed := skillAssignmentToModel(tenantID, skillID, &list[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *ManagedSkillAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ManagedSkillAssignmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, ok := skillAssignmentToWrite(ctx, plan, &resp.Diagnostics)
	if !ok {
		return
	}
	tenantID, skillID := r.resolveTenant(state.TenantID), state.SkillID.ValueString()
	got, err := r.sdk.ManagedSkills().UpdateAssignment(ctx, tenantID, skillID, state.AssignmentID.ValueString(), body)
	if err != nil {
		addSkillAssignmentError(&resp.Diagnostics, "Failed to update managed skill assignment", err)
		return
	}
	refreshed := skillAssignmentToModel(tenantID, skillID, got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *ManagedSkillAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ManagedSkillAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.sdk.ManagedSkills().DeleteAssignment(ctx, r.resolveTenant(state.TenantID),
		state.SkillID.ValueString(), state.AssignmentID.ValueString())
	if err != nil && !errors.Is(err, adminapi.ErrNotFound) {
		addSkillsError(&resp.Diagnostics, "Failed to delete managed skill assignment", "skills:distribute", err)
	}
}

func (r *ManagedSkillAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	valid := len(parts) == 3
	for _, p := range parts {
		valid = valid && uuidPattern.MatchString(p)
	}
	if !valid {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected `<tenant_id>/<skill_id>/<assignment_id>`, three lower-case UUIDs, got %q.", req.ID))
		return
	}
	for attr, v := range map[string]string{"id": req.ID, "tenant_id": parts[0], "skill_id": parts[1], "assignment_id": parts[2]} {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attr), v)...)
	}
}

func skillAssignmentToWrite(ctx context.Context, m ManagedSkillAssignmentResourceModel, diags *diag.Diagnostics) (adminapi.ManagedSkillAssignmentWrite, bool) {
	mode := gen.SkillAssignmentRequestMode(m.Mode.ValueString())
	agents := sortedSetStrings(ctx, m.Agents)
	body := adminapi.ManagedSkillAssignmentWrite{Mode: &mode, Agents: &agents}
	ids := sortedSetStrings(ctx, m.DeviceGroupIDs)
	groups := make([]adminapi.UUID, 0, len(ids))
	for _, s := range ids {
		u, err := parseUUID(s)
		if err != nil {
			diags.AddAttributeError(path.Root("device_group_ids"), "Invalid UUID", s)
			return body, false
		}
		groups = append(groups, u)
	}
	body.DeviceGroupIds = &groups
	if v := m.VersionID; !v.IsNull() && !v.IsUnknown() {
		u, err := parseUUID(v.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("version_id"), "Invalid UUID", v.ValueString())
			return body, false
		}
		body.VersionId = &u
	}
	return body, true
}

func skillAssignmentToModel(tenantID, skillID string, a *adminapi.ManagedSkillAssignment) ManagedSkillAssignmentResourceModel {
	groups := []string{}
	if a.DeviceGroupIds != nil {
		for _, g := range *a.DeviceGroupIds {
			groups = append(groups, g.String())
		}
	}
	m := ManagedSkillAssignmentResourceModel{
		TenantID:              types.StringValue(tenantID),
		SkillID:               types.StringValue(skillID),
		AssignmentID:          uuidPtrToTF(a.Id),
		VersionID:             uuidPtrToTF(a.VersionId),
		Mode:                  strPtrToTF(a.Mode),
		Agents:                stringSetValue(a.Agents),
		DeviceGroupIDs:        stringSetValue(&groups),
		ResolvedVersionID:     uuidPtrToTF(a.ResolvedVersionId),
		ResolvedVersionNumber: int32PtrToTF(a.ResolvedVersionNumber),
		CreatedAt:             timePtrToTF(a.CreatedAt),
		CreatedBy:             strPtrToTF(a.CreatedBy),
		UpdatedAt:             timePtrToTF(a.UpdatedAt),
		UpdatedBy:             strPtrToTF(a.UpdatedBy),
	}
	m.ID = types.StringValue(tenantID + "/" + skillID + "/" + m.AssignmentID.ValueString())
	return m
}

func addSkillAssignmentError(diags *diag.Diagnostics, op string, err error) {
	if errors.Is(err, adminapi.ErrConflict) {
		diags.AddError(op+" — a device group is already assigned this skill",
			"A device group can be in only one assignment of a skill. Add the group to that assignment, or "+
				"remove it there first.\n\nDetails: "+err.Error())
		return
	}
	addSkillsError(diags, op, "skills:distribute", err)
}
