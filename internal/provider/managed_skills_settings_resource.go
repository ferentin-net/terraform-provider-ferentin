package provider

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// ManagedSkillsSettingsResource is the `ferentin_managed_skills_settings`
// resource: the tenant's approved-skills-only lock (ferentin-platform#3741).
// One per tenant; it always reads, and the platform has no DELETE for it.
type ManagedSkillsSettingsResource struct{ tenantResource }

type ManagedSkillsSettingsResourceModel struct {
	ID             types.String `tfsdk:"id"`
	TenantID       types.String `tfsdk:"tenant_id"`
	ApprovedOnly   types.Bool   `tfsdk:"approved_only"`
	SectionVersion types.Int64  `tfsdk:"section_version"`
}

func NewManagedSkillsSettingsResource() resource.Resource { return &ManagedSkillsSettingsResource{} }

var (
	_ resource.ResourceWithConfigure   = (*ManagedSkillsSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*ManagedSkillsSettingsResource)(nil)
)

func (r *ManagedSkillsSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_skills_settings"
}

func (r *ManagedSkillsSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Whether managed devices may use only the skills your organization distributes. " +
			"One per tenant; creating this resource adopts the tenant's setting and writes the configured " +
			"value over it.\n\n" +
			"~> **`approved_only = true` applies to every device in the tenant.** People lose the skills they " +
			"installed themselves in each agent that supports the lock, until it is turned off. Assign the " +
			"skills they need first.\n\n" +
			"~> **Destroy does not turn the lock off.** The platform cannot delete this setting, so destroying " +
			"the resource leaves it in force, with a warning. Apply `approved_only = false` first to turn it " +
			"off.\n\n" +
			"Needs `skills:r` and `skills:distribute`." + managedSkillsScopeNote + "\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_managed_skills_settings.this <tenant_id>\n" +
			"```",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The tenant id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant_id": tenantIDAttribute(),
			"approved_only": schema.BoolAttribute{Required: true,
				MarkdownDescription: "`true` asks each endpoint to lock the agents that support it to managed skills."},
			"section_version": schema.Int64Attribute{Computed: true,
				MarkdownDescription: "Version of the managed-skills list devices acknowledge. Assignments and " +
					"approvals move it too. Null before any change."},
		},
	}
}

func (r *ManagedSkillsSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ManagedSkillsSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)
	got, err := r.sdk.ManagedSkills().SetApprovedOnly(ctx, tenantID, plan.ApprovedOnly.ValueBool())
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to write managed skills settings", "skills:distribute", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, managedSkillsSettingsToModel(tenantID, got))...)
}

func (r *ManagedSkillsSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ManagedSkillsSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	got, err := r.sdk.ManagedSkills().GetSettings(ctx, tenantID)
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to read managed skills settings", "skills:r", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, managedSkillsSettingsToModel(tenantID, got))...)
}

func (r *ManagedSkillsSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ManagedSkillsSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)
	got, err := r.sdk.ManagedSkills().SetApprovedOnly(ctx, tenantID, plan.ApprovedOnly.ValueBool())
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to update managed skills settings", "skills:distribute", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, managedSkillsSettingsToModel(tenantID, got))...)
}

// Delete calls nothing: turning the lock off as a side effect of removing a
// block would let unapproved skills back onto every device.
func (r *ManagedSkillsSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ManagedSkillsSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.AddWarning("Managed skills settings removed from state, but STILL IN FORCE",
		fmt.Sprintf("The platform cannot delete this setting, so Terraform has stopped managing it and left "+
			"approved_only = %t. To change it, use the admin console, or apply the value you want before "+
			"destroying.", state.ApprovedOnly.ValueBool()))
}

func (r *ManagedSkillsSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the tenant id (a UUID), got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

func managedSkillsSettingsToModel(tenantID string, s *adminapi.ManagedSkillsSettings) ManagedSkillsSettingsResourceModel {
	return ManagedSkillsSettingsResourceModel{
		ID:             types.StringValue(tenantID),
		TenantID:       types.StringValue(tenantID),
		ApprovedOnly:   types.BoolValue(s.ApprovedOnly != nil && *s.ApprovedOnly),
		SectionVersion: int64PtrToTF(s.SectionVersion),
	}
}
