package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ---------------------------------------------------------------------------
// ferentin_managed_skills

type ManagedSkillsDataSource struct{ endpointListDataSource }

type ManagedSkillsDataSourceModel struct {
	TenantID types.String           `tfsdk:"tenant_id"`
	Skills   []ManagedSkillListItem `tfsdk:"skills"`
}

type ManagedSkillListItem struct {
	SkillID             types.String `tfsdk:"skill_id"`
	ImportID            types.String `tfsdk:"import_id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	VersionCount        types.Int64  `tfsdk:"version_count"`
	RequiredGroupCount  types.Int64  `tfsdk:"required_group_count"`
	LatestVersionID     types.String `tfsdk:"latest_version_id"`
	LatestVersionNumber types.Int64  `tfsdk:"latest_version_number"`
	LatestVersionStatus types.String `tfsdk:"latest_version_status"`
}

func NewManagedSkillsDataSource() datasource.DataSource { return &ManagedSkillsDataSource{} }

var _ datasource.DataSourceWithConfigure = (*ManagedSkillsDataSource)(nil)

func (d *ManagedSkillsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_skills"
}

func (d *ManagedSkillsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "List every managed skill in the tenant, sorted by name: the skills with at least " +
			"one uploaded version. Skills written for Ferentin's own agents, which have none, are left out.\n\n" +
			"Every item carries `import_id`, which `ferentin_managed_skill`'s `import` block takes.\n\n" +
			"Needs `skills:r`." + managedSkillsScopeNote,
		Attributes: map[string]schema.Attribute{
			"tenant_id": schema.StringAttribute{Optional: true,
				MarkdownDescription: "Tenant to list. Defaults to the provider's."},
			"skills": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"skill_id":      schema.StringAttribute{Computed: true},
					"import_id":     schema.StringAttribute{Computed: true, MarkdownDescription: "`<tenant_id>/<skill_id>`, for an `import` block."},
					"name":          schema.StringAttribute{Computed: true},
					"description":   schema.StringAttribute{Computed: true},
					"version_count": schema.Int64Attribute{Computed: true},
					"required_group_count": schema.Int64Attribute{Computed: true,
						MarkdownDescription: "How many device groups the skill is required on."},
					"latest_version_id":     schema.StringAttribute{Computed: true},
					"latest_version_number": schema.Int64Attribute{Computed: true},
					"latest_version_status": schema.StringAttribute{Computed: true, MarkdownDescription: "`draft`, `approved` or `revoked`."},
				}},
			},
		},
	}
}

func (d *ManagedSkillsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ManagedSkillsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := dpCatalogTenant(data.TenantID, d.tenantID)
	skills, err := d.sdk.ManagedSkills().ListSkills(ctx, tenantID)
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to list managed skills", "skills:r", err)
		return
	}
	data.Skills = []ManagedSkillListItem{}
	for _, s := range skills {
		if s.Id == nil || s.VersionCount == nil || *s.VersionCount == 0 {
			continue
		}
		item := ManagedSkillListItem{
			SkillID:            uuidPtrToTF(s.Id),
			ImportID:           types.StringValue(tenantID + "/" + s.Id.String()),
			Name:               strPtrToTF(s.Slug),
			Description:        strPtrToTF(s.Description),
			VersionCount:       int32PtrToTF(s.VersionCount),
			RequiredGroupCount: int32PtrToTF(s.RequiredGroupCount),
		}
		if v := s.LatestVersion; v != nil {
			item.LatestVersionID = uuidPtrToTF(v.Id)
			item.LatestVersionNumber = int32PtrToTF(v.VersionNumber)
			item.LatestVersionStatus = strPtrToTF(v.Status)
		}
		data.Skills = append(data.Skills, item)
	}
	sort.SliceStable(data.Skills, func(i, j int) bool {
		return data.Skills[i].Name.ValueString() < data.Skills[j].Name.ValueString()
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// ---------------------------------------------------------------------------
// ferentin_managed_skill_versions

type ManagedSkillVersionsDataSource struct{ endpointListDataSource }

type ManagedSkillVersionsDataSourceModel struct {
	TenantID types.String                  `tfsdk:"tenant_id"`
	SkillID  types.String                  `tfsdk:"skill_id"`
	Versions []ManagedSkillVersionListItem `tfsdk:"versions"`
}

type ManagedSkillVersionListItem struct {
	VersionID           types.String `tfsdk:"version_id"`
	VersionNumber       types.Int64  `tfsdk:"version_number"`
	Status              types.String `tfsdk:"status"`
	ApprovalRequirement types.String `tfsdk:"approval_requirement"`
	ScanState           types.String `tfsdk:"scan_state"`
	ScanSeverity        types.String `tfsdk:"scan_severity"`
	ContentSHA256       types.String `tfsdk:"content_sha256"`
	Note                types.String `tfsdk:"note"`
	UploadedBy          types.String `tfsdk:"uploaded_by"`
	CreatedAt           types.String `tfsdk:"created_at"`
	ApprovedBy          types.String `tfsdk:"approved_by"`
	ApprovedAt          types.String `tfsdk:"approved_at"`
}

func NewManagedSkillVersionsDataSource() datasource.DataSource {
	return &ManagedSkillVersionsDataSource{}
}

var _ datasource.DataSourceWithConfigure = (*ManagedSkillVersionsDataSource)(nil)

func (d *ManagedSkillVersionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_skill_versions"
}

func (d *ManagedSkillVersionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "List a managed skill's versions, newest first, to pin an approved one on " +
			"`ferentin_managed_skill_assignment` or to see what is waiting for review.\n\n" +
			"Needs `skills:r`." + managedSkillsScopeNote,
		Attributes: map[string]schema.Attribute{
			"tenant_id": schema.StringAttribute{Optional: true,
				MarkdownDescription: "Tenant to read. Defaults to the provider's."},
			"skill_id": schema.StringAttribute{Required: true,
				MarkdownDescription: "UUID of the skill.",
				Validators:          []validator.String{stringvalidator.RegexMatches(uuidPattern, "must be a lower-case UUID")}},
			"versions": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"version_id":     schema.StringAttribute{Computed: true},
					"version_number": schema.Int64Attribute{Computed: true},
					"status":         schema.StringAttribute{Computed: true, MarkdownDescription: "`draft`, `approved` or `revoked`."},
					"approval_requirement": schema.StringAttribute{Computed: true, MarkdownDescription: "What approving it takes now: " +
						"`scan_pending`, `approvable`, `accept_medium`, `override_scan`, or `none` when it is not a draft."},
					"scan_state":     schema.StringAttribute{Computed: true, MarkdownDescription: "`pending`, `running`, `complete` or `error`."},
					"scan_severity":  schema.StringAttribute{Computed: true, MarkdownDescription: "`none`, `low`, `medium` or `high`."},
					"content_sha256": schema.StringAttribute{Computed: true},
					"note":           schema.StringAttribute{Computed: true},
					"uploaded_by":    schema.StringAttribute{Computed: true},
					"created_at":     schema.StringAttribute{Computed: true},
					"approved_by":    schema.StringAttribute{Computed: true},
					"approved_at":    schema.StringAttribute{Computed: true},
				}},
			},
		},
	}
}

func (d *ManagedSkillVersionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ManagedSkillVersionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	versions, err := d.sdk.ManagedSkills().ListVersions(ctx, dpCatalogTenant(data.TenantID, d.tenantID), data.SkillID.ValueString())
	if err != nil {
		addSkillsError(&resp.Diagnostics, "Failed to list managed skill versions", "skills:r", err)
		return
	}
	data.Versions = make([]ManagedSkillVersionListItem, 0, len(versions))
	for _, v := range versions {
		data.Versions = append(data.Versions, ManagedSkillVersionListItem{
			VersionID: uuidPtrToTF(v.Id), VersionNumber: int32PtrToTF(v.VersionNumber),
			Status: strPtrToTF(v.Status), ApprovalRequirement: strPtrToTF(v.ApprovalRequirement),
			ScanState: strPtrToTF(v.ScanState), ScanSeverity: strPtrToTF(v.ScanSeverity),
			ContentSHA256: strPtrToTF(v.ContentSha256), Note: strPtrToTF(v.Note),
			UploadedBy: strPtrToTF(v.UploadedBy), CreatedAt: timePtrToTF(v.CreatedAt),
			ApprovedBy: strPtrToTF(v.ApprovedBy), ApprovedAt: timePtrToTF(v.ApprovedAt),
		})
	}
	sort.SliceStable(data.Versions, func(i, j int) bool {
		return data.Versions[i].VersionNumber.ValueInt64() > data.Versions[j].VersionNumber.ValueInt64()
	})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
