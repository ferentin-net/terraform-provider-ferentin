package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

const (
	skillStatusApproved = "approved"
	skillStatusRevoked  = "revoked"
)

// ManagedSkillResource is the `ferentin_managed_skill` resource: an agent
// skill the tenant distributes to its endpoints (ferentin-platform#3741),
// uploaded from a folder.
//
//   - A version is immutable, so a changed folder uploads another version. The
//     change shows at plan because the folder's digest is computed locally, the
//     same digest the platform and devices compute.
//   - State follows the version whose files the folder holds, not whichever is
//     newest.
//   - Approval is a person's, in the console. The platform refuses it from the
//     uploader, so nothing here offers it.
type ManagedSkillResource struct{ tenantResource }

type ManagedSkillResourceModel struct {
	ID        types.String `tfsdk:"id"`
	TenantID  types.String `tfsdk:"tenant_id"`
	SkillID   types.String `tfsdk:"skill_id"`
	SourceDir types.String `tfsdk:"source_dir"`
	Note      types.String `tfsdk:"note"`

	Name                types.String `tfsdk:"name"`
	ContentSHA256       types.String `tfsdk:"content_sha256"`
	VersionID           types.String `tfsdk:"version_id"`
	VersionNumber       types.Int64  `tfsdk:"version_number"`
	LatestVersionNumber types.Int64  `tfsdk:"latest_version_number"`
	Status              types.String `tfsdk:"status"`
	ApprovalRequirement types.String `tfsdk:"approval_requirement"`
	ScanState           types.String `tfsdk:"scan_state"`
	ScanSeverity        types.String `tfsdk:"scan_severity"`
	AllowedTools        types.List   `tfsdk:"allowed_tools"`
	Files               types.List   `tfsdk:"files"`
	FileCount           types.Int64  `tfsdk:"file_count"`
	UploadedBy          types.String `tfsdk:"uploaded_by"`
	CreatedAt           types.String `tfsdk:"created_at"`
}

func NewManagedSkillResource() resource.Resource { return &ManagedSkillResource{} }

var (
	_ resource.ResourceWithConfigure   = (*ManagedSkillResource)(nil)
	_ resource.ResourceWithImportState = (*ManagedSkillResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*ManagedSkillResource)(nil)
)

func (r *ManagedSkillResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_skill"
}

func (r *ManagedSkillResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An agent skill your organization distributes to managed devices, uploaded from a " +
			"folder that holds `SKILL.md`. Ferentin scans each version, a person approves it, and " +
			"`ferentin_managed_skill_assignment` sends it to device groups, where the endpoint installs it into " +
			"Claude Code and Codex.\n\n" +
			"**Versions.** A version never changes. When a file in the folder changes, the plan shows a new " +
			"`content_sha256` and the apply uploads the next version. A folder that goes back to the files of " +
			"an earlier version is not uploaded again; the resource follows that earlier version.\n\n" +
			"**Approval stays with a person.** A new version is a `draft` and reaches no device until someone " +
			"approves it in the admin console. The platform refuses an approval from whoever uploaded the " +
			"version, so Terraform cannot give it. Until then, devices keep the last approved version.\n\n" +
			"**What is uploaded.** Every regular file in the folder, with its executable bit, whether " +
			"or not git ignores it: check `files` in the plan. `.git`, `.DS_Store`, `__MACOSX`, `__pycache__` and " +
			"empty folders are left out. A symbolic link is refused, and so is a `.env` file (`.env`, `.envrc`, " +
			"`.env.local`, but not `.env.example`). Up to 2,048 " +
			"files and folders, 16 MiB a file and 32 MiB in all. Windows has no executable bit, so run applies " +
			"for a skill with scripts from macOS or Linux: from Windows the same files are another version.\n\n" +
			"**Renaming.** Changing `name` in `SKILL.md` makes another skill, so the old one would be deleted and " +
			"its assignments removed from devices before the new one is approved. The plan refuses this once the " +
			"skill has an approved version. Instead, add a second `ferentin_managed_skill` for the new name, get it " +
			"approved, move the assignments to it, and then remove the old resource.\n\n" +
			"~> **Destroy deletes the skill**, with all its versions and their review record. The platform " +
			"refuses while the skill is assigned to a device group, and refuses to delete a skill that is " +
			"published or has an approved version unless the client also holds `skills:publish`.\n\n" +
			"Needs `skills:r` and `skills:rw`." + managedSkillsScopeNote + "\n\n" +
			"## Import\n\n" +
			"```\n" +
			"terraform import ferentin_managed_skill.example <tenant_id>/<skill_id>\n" +
			"```\n\n" +
			"`data.ferentin_managed_skills` lists each skill's `import_id`. An import starts from the skill's " +
			"newest version; if the folder holds the same files, nothing is uploaded.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep,
				MarkdownDescription: "`<tenant_id>/<skill_id>`."},
			"tenant_id": tenantIDAttribute(),
			"skill_id": schema.StringAttribute{Computed: true, PlanModifiers: keep,
				MarkdownDescription: "UUID of the skill, which `ferentin_managed_skill_assignment` takes."},
			"source_dir": schema.StringAttribute{
				MarkdownDescription: "Folder that holds `SKILL.md`, e.g. `\"${path.module}/skills/release-notes\"`. " +
					"`SKILL.md` must start with YAML frontmatter whose `name` is lower-case words joined by " +
					"hyphens.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"note": schema.StringAttribute{
				MarkdownDescription: "Note for the reviewer, recorded with the version when it is uploaded. " +
					"Changing it alone uploads nothing; it goes with the next version.",
				Optional: true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The skill's name: the `name` in `SKILL.md`, and the folder devices install " +
					"it into. Changing it in `SKILL.md` replaces the skill. The plan refuses " +
					"that once the skill has an approved version or is published; see Renaming above.",
				Computed: true, PlanModifiers: keep,
			},
			"content_sha256": schema.StringAttribute{
				MarkdownDescription: "Digest of the folder's files, paths and executable bits. The same value " +
					"identifies an installed copy in the device inventory.",
				Computed: true, PlanModifiers: keep,
			},
			"version_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the version that holds the folder's files.",
				Computed:            true, PlanModifiers: keep,
			},
			"version_number": schema.Int64Attribute{
				MarkdownDescription: "Its number: 1 for the skill's first version.",
				Computed:            true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"latest_version_number": schema.Int64Attribute{
				MarkdownDescription: "Number of the skill's newest version. Higher than `version_number` when " +
					"someone uploaded a version outside Terraform, or the folder went back to earlier files.",
				Computed: true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`draft`, `approved` or `revoked`.", Computed: true,
			},
			"approval_requirement": schema.StringAttribute{
				MarkdownDescription: "What approving the version takes now: `scan_pending`, `approvable`, " +
					"`accept_medium` (a written acceptance), `override_scan` (a high finding or a failed scan), " +
					"or `none` when it is not a draft.",
				Computed: true,
			},
			"scan_state": schema.StringAttribute{
				MarkdownDescription: "`pending`, `running`, `complete` or `error`.", Computed: true,
			},
			"scan_severity": schema.StringAttribute{
				MarkdownDescription: "Worst finding of a complete scan: `none`, `low`, `medium` or `high`.",
				Computed:            true,
			},
			"allowed_tools": schema.ListAttribute{
				MarkdownDescription: "The tools `SKILL.md`'s `allowed-tools` pre-approves while the skill runs, " +
					"on every device it is installed on. Null when it has none.",
				Computed: true, ElementType: types.StringType,
			},
			"files": schema.ListAttribute{
				MarkdownDescription: "The files in the folder, so that a plan shows what an upload would put on " +
					"devices.",
				Computed: true, ElementType: types.StringType,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"file_count":  schema.Int64Attribute{Computed: true},
			"uploaded_by": schema.StringAttribute{Computed: true},
			"created_at": schema.StringAttribute{Computed: true,
				MarkdownDescription: "When the version was uploaded (RFC 3339)."},
		},
	}
}

// ModifyPlan reads the folder, so an edited file plans as a new version and a
// broken folder fails the plan instead of the apply.
func (r *ManagedSkillResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	var state ManagedSkillResourceModel
	exists := !req.State.Raw.IsNull()
	if exists {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if req.Plan.Raw.IsNull() {
		resp.Diagnostics.AddWarning(fmt.Sprintf("Destroying managed skill %q deletes all its versions", state.Name.ValueString()),
			"Every version and its review record is deleted, including versions uploaded outside Terraform. Its "+
				"assignments in this configuration are removed from devices first. If the skill is published or has "+
				"an approved version and the provider's client lacks `skills:publish`, the platform then refuses to "+
				"delete the skill itself.")
		return
	}
	var dir types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("source_dir"), &dir)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name, digest, files := types.StringUnknown(), types.StringUnknown(), types.ListUnknown(types.StringType)
	if !dir.IsUnknown() {
		tree, err := readSkillTree(dir.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("source_dir"), "Cannot upload this skill folder", err.Error())
			return
		}
		name, digest = types.StringValue(tree.name), types.StringValue(tree.digest)
		paths := tree.paths()
		files = stringSliceToList(&paths)
	}
	set := func(attr string, v any) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(attr), v)...)
	}
	set("name", name)
	set("content_sha256", digest)
	set("files", files)
	if !exists {
		return
	}
	// A skill with no versions has no name in state yet; it gets one in place.
	if !name.IsUnknown() && !state.Name.IsNull() && !name.Equal(state.Name) {
		r.refuseUnsafeRename(ctx, state, name.ValueString(), &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("name"))
	}
	if digest.Equal(state.ContentSHA256) {
		if state.Status.ValueString() == skillStatusRevoked {
			resp.Diagnostics.AddAttributeWarning(path.Root("source_dir"),
				fmt.Sprintf("Version %d of managed skill %q is revoked", state.VersionNumber.ValueInt64(), state.Name.ValueString()),
				"The folder holds the files of a revoked version, which no device receives. Change the files to "+
					"upload a new version.")
		}
		return
	}
	set("version_id", types.StringUnknown())
	set("version_number", types.Int64Unknown())
	set("latest_version_number", types.Int64Unknown())
	set("status", types.StringUnknown())
	set("approval_requirement", types.StringUnknown())
	set("scan_state", types.StringUnknown())
	set("scan_severity", types.StringUnknown())
	set("allowed_tools", types.ListUnknown(types.StringType))
	set("file_count", types.Int64Unknown())
	set("uploaded_by", types.StringUnknown())
	set("created_at", types.StringUnknown())
}

// refuseUnsafeRename stops a new name in SKILL.md from replacing a skill that
// devices may have. Terraform would remove the assignments, then delete the
// skill, which the platform refuses with 403 for a client without
// skills:publish, so the apply would stop with the skill off every device. A
// client that may delete it still leaves devices without the skill until a
// person approves the new one.
func (r *ManagedSkillResource) refuseUnsafeRename(ctx context.Context, state ManagedSkillResourceModel, newName string, diags *diag.Diagnostics) {
	if r.sdk == nil {
		return
	}
	tenantID, skillID := r.resolveTenant(state.TenantID), state.SkillID.ValueString()
	versions, err := r.sdk.ManagedSkills().ListVersions(ctx, tenantID, skillID)
	if err != nil {
		addSkillsError(diags, "Failed to check whether the skill can be renamed", "skills:r", err)
		return
	}
	reason := ""
	for _, v := range versions {
		if v.Status != nil && *v.Status == skillStatusApproved {
			reason = "has an approved version"
		}
	}
	if reason == "" {
		skills, err := r.sdk.ManagedSkills().ListSkills(ctx, tenantID)
		if err != nil {
			addSkillsError(diags, "Failed to check whether the skill can be renamed", "skills:r", err)
			return
		}
		for _, s := range skills {
			if s.Id != nil && s.Id.String() == skillID && s.Status != nil && *s.Status == "published" {
				reason = "is published"
			}
		}
	}
	if reason == "" {
		return
	}
	diags.AddAttributeError(path.Root("source_dir"),
		fmt.Sprintf("Renaming managed skill %q to %q would take it off devices", state.Name.ValueString(), newName),
		"The skill "+reason+". A new name in SKILL.md is another skill, so Terraform would remove this one's "+
			"assignments and delete it before anyone can approve the new one.\n\nTo rename it safely:\n"+
			"  1. Put the old name back here.\n"+
			"  2. Add a second ferentin_managed_skill, with its own folder, for the new name, and have it approved.\n"+
			"  3. Point the assignments at the new skill.\n"+
			"  4. Remove this resource.")
}

func (r *ManagedSkillResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ManagedSkillResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(plan.TenantID)
	tree, ok := readPlannedSkill(plan, &resp.Diagnostics)
	if !ok {
		return
	}
	paths := tree.paths()
	plan.Files = stringSliceToList(&paths)

	// An upload under a name the tenant already has would add a version to that
	// skill, whoever made it, so taking one over has to be an import.
	skills, err := r.sdk.ManagedSkills().ListSkills(ctx, tenantID)
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to check for an existing skill", "skills:r", err)
		return
	}
	for _, s := range skills {
		if s.Slug != nil && *s.Slug == tree.name && s.Id != nil {
			resp.Diagnostics.AddError(fmt.Sprintf("The tenant already has a skill named %q", tree.name),
				fmt.Sprintf("Import it to manage it here, or change the name in SKILL.md:\n\n"+
					"  terraform import <address> %s/%s", tenantID, s.Id.String()))
			return
		}
	}

	v, err := r.sdk.ManagedSkills().Upload(ctx, tenantID, adminapi.ManagedSkillUpload{
		Files: tree.uploadFiles(), Note: stringPtrOrNil(plan.Note),
	})
	if errors.Is(err, adminapi.ErrConflict) {
		// The name was free a moment ago. Whose upload took it is not knowable
		// here: another client's, or this one's, saved though its answer was a 5xx.
		resp.Diagnostics.AddError(fmt.Sprintf("Managed skill %q was uploaded during this apply", tree.name),
			"The platform already holds these files, from this apply or from another client. Check the skill in the "+
				"admin console, then import it (data.ferentin_managed_skills lists its import_id).\n\nDetails: "+err.Error())
		return
	}
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to upload managed skill", "skills:rw", err)
		return
	}
	state := managedSkillToModel(tenantID, plan, v, v.VersionNumber)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	warnNeedsApproval(&resp.Diagnostics, state)
}

func (r *ManagedSkillResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ManagedSkillResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	versions, err := r.sdk.ManagedSkills().ListVersions(ctx, tenantID, state.SkillID.ValueString())
	if err != nil {
		if errors.Is(err, adminapi.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		addSkillsError(&resp.Diagnostics, "Failed to read managed skill", "skills:r", err)
		return
	}
	latest := newestSkillVersion(versions)
	if latest == nil {
		// A skill authored for Ferentin's own agents, or one that was never
		// uploaded to, has no versions. The next apply uploads one.
		resp.Diagnostics.AddWarning("Managed skill has no versions",
			"The skill exists but holds no uploaded version. Applying uploads the folder as its first.")
		empty := managedSkillToModel(tenantID, state, &adminapi.ManagedSkillVersion{}, nil)
		empty.Name = state.Name
		resp.Diagnostics.Append(resp.State.Set(ctx, &empty)...)
		return
	}
	current := latest // after an import, or if the version is gone
	for i := range versions {
		if versions[i].Id != nil && versions[i].Id.String() == state.VersionID.ValueString() {
			current = &versions[i]
		}
	}
	refreshed := managedSkillToModel(tenantID, state, current, latest.VersionNumber)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *ManagedSkillResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ManagedSkillResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	skillID := state.SkillID.ValueString()
	plan.SkillID = state.SkillID
	tree, ok := readPlannedSkill(plan, &resp.Diagnostics)
	if !ok {
		return
	}
	paths := tree.paths()
	plan.Files = stringSliceToList(&paths)

	// Set when the platform refused the upload because a version already holds
	// exactly these files; the resource then follows that version.
	var duplicate error
	if tree.digest != state.ContentSHA256.ValueString() {
		id, err := parseUUID(skillID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid skill_id in state", err.Error())
			return
		}
		v, err := r.sdk.ManagedSkills().Upload(ctx, tenantID, adminapi.ManagedSkillUpload{
			Files: tree.uploadFiles(), Note: stringPtrOrNil(plan.Note), SkillId: &id,
		})
		switch {
		case err == nil:
			m := managedSkillToModel(tenantID, plan, v, v.VersionNumber)
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
			warnNeedsApproval(&resp.Diagnostics, m)
			return
		case errors.Is(err, adminapi.ErrConflict):
			duplicate = err
		default:
			addSkillsError(&resp.Diagnostics, "Failed to upload managed skill version", "skills:rw", err)
			return
		}
	}

	versions, err := r.sdk.ManagedSkills().ListVersions(ctx, tenantID, skillID)
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to read managed skill", "skills:r", err)
		return
	}
	latest := newestSkillVersion(versions)
	var current *adminapi.ManagedSkillVersion
	for i := range versions {
		v := &versions[i]
		if v.Id == nil {
			continue
		}
		if duplicate == nil {
			if v.Id.String() == state.VersionID.ValueString() {
				current = v
			}
		} else if v.ContentSha256 != nil && *v.ContentSha256 == tree.digest &&
			(v.Status == nil || *v.Status != skillStatusRevoked) {
			current = v
		}
	}
	if current == nil {
		if duplicate != nil {
			addSkillsError(&resp.Diagnostics, "Failed to upload managed skill version", "skills:rw", duplicate)
			return
		}
		resp.Diagnostics.AddError("Managed skill version not found",
			"The skill no longer holds the version in state. Run `terraform plan` again.")
		return
	}
	m := managedSkillToModel(tenantID, plan, current, latest.VersionNumber)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if duplicate != nil && !m.VersionNumber.Equal(m.LatestVersionNumber) {
		resp.Diagnostics.AddWarning(fmt.Sprintf("Managed skill %q went back to version %d", m.Name.ValueString(), m.VersionNumber.ValueInt64()),
			fmt.Sprintf("The folder holds the files of an earlier version, so nothing was uploaded. An assignment "+
				"without version_id follows the approved version with the highest number, up to %d, not this one. "+
				"To send this version, set the assignment's version_id to %s, or revoke the later versions.",
				m.LatestVersionNumber.ValueInt64(), m.VersionID.ValueString()))
	}
}

func (r *ManagedSkillResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ManagedSkillResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.sdk.ManagedSkills().DeleteSkill(ctx, r.resolveTenant(state.TenantID), state.SkillID.ValueString())
	switch {
	case err == nil, errors.Is(err, adminapi.ErrNotFound):
	case errors.Is(err, adminapi.ErrConflict):
		resp.Diagnostics.AddError("Failed to delete managed skill — still assigned",
			"The skill is assigned to device groups. Remove its assignments first, including any made in the "+
				"admin console.\n\nDetails: "+err.Error())
	case errors.Is(err, adminapi.ErrForbidden):
		resp.Diagnostics.AddError("Failed to delete managed skill — insufficient permissions",
			"Deleting a skill needs `skills:rw`, and also `skills:publish` once it is published or has an "+
				"approved version. "+
				"Delete it in the admin console, or drop it from state with `terraform state rm`.\n\nDetails: "+
				err.Error())
	default:
		addSDKError(&resp.Diagnostics, "Failed to delete managed skill", err)
	}
}

func (r *ManagedSkillResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tenantID, id, diags := parseTenantScopedImportID(req.ID, r.tenantID, "skill")
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), tenantID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("skill_id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tenantID+"/"+id)...)
}

// readPlannedSkill reads the folder again at apply. Files that changed since
// the plan are refused: what was reviewed is not what would be uploaded.
func readPlannedSkill(plan ManagedSkillResourceModel, diags interface {
	AddAttributeError(path.Path, string, string)
}) (*skillTree, bool) {
	tree, err := readSkillTree(plan.SourceDir.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("source_dir"), "Cannot upload this skill folder", err.Error())
		return nil, false
	}
	if !plan.ContentSHA256.IsUnknown() && plan.ContentSHA256.ValueString() != tree.digest {
		diags.AddAttributeError(path.Root("source_dir"), "The skill folder changed since the plan",
			"Its files are not the ones the plan was made from. Run `terraform plan` again.")
		return nil, false
	}
	return tree, true
}

func newestSkillVersion(versions []adminapi.ManagedSkillVersion) *adminapi.ManagedSkillVersion {
	var latest *adminapi.ManagedSkillVersion
	for i := range versions {
		v := &versions[i]
		if v.VersionNumber != nil && (latest == nil || *v.VersionNumber > *latest.VersionNumber) {
			latest = v
		}
	}
	return latest
}

func warnNeedsApproval(diags interface{ AddWarning(string, string) }, m ManagedSkillResourceModel) {
	if m.Status.ValueString() == skillStatusApproved {
		return
	}
	diags.AddWarning(fmt.Sprintf("Version %d of managed skill %q needs approval", m.VersionNumber.ValueInt64(), m.Name.ValueString()),
		"It was uploaded as a draft and reaches no device until someone other than the uploader approves it in "+
			"the admin console, after its scan finishes.")
}

// managedSkillToModel maps a version into state. prior supplies what the
// platform does not return (source_dir, and the note as configured).
func managedSkillToModel(tenantID string, prior ManagedSkillResourceModel, v *adminapi.ManagedSkillVersion, latest *int32) ManagedSkillResourceModel {
	m := ManagedSkillResourceModel{
		TenantID:            types.StringValue(tenantID),
		SkillID:             prior.SkillID,
		SourceDir:           prior.SourceDir,
		Files:               prior.Files,
		Note:                prior.Note,
		Name:                strPtrToTF(v.SkillName),
		ContentSHA256:       strPtrToTF(v.ContentSha256),
		VersionID:           uuidPtrToTF(v.Id),
		VersionNumber:       int32PtrToTF(v.VersionNumber),
		LatestVersionNumber: int32PtrToTF(latest),
		Status:              strPtrToTF(v.Status),
		ApprovalRequirement: strPtrToTF(v.ApprovalRequirement),
		ScanState:           strPtrToTF(v.ScanState),
		ScanSeverity:        strPtrToTF(v.ScanSeverity),
		AllowedTools:        stringSliceToList(v.AllowedTools),
		FileCount:           int32PtrToTF(v.FileCount),
		UploadedBy:          strPtrToTF(v.UploadedBy),
		CreatedAt:           timePtrToTF(v.CreatedAt),
	}
	if v.SkillId != nil {
		m.SkillID = types.StringValue(v.SkillId.String())
	}
	m.ID = types.StringValue(tenantID + "/" + m.SkillID.ValueString())
	return m
}

func uuidPtrToTF(u *adminapi.UUID) types.String {
	if u == nil {
		return types.StringNull()
	}
	return types.StringValue(u.String())
}
