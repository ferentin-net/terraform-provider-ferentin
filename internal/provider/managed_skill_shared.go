package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// tenantResource is what every tenant-scoped resource holds: the SDK client
// and the provider's default tenant.
type tenantResource struct {
	sdk      *adminapi.SDKClient
	tenantID string
}

func (r *tenantResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected ProviderData, got %T", req.ProviderData))
		return
	}
	r.sdk = pd.SDK
	r.tenantID = pd.TenantID
}

func (r *tenantResource) resolveTenant(perResource types.String) string {
	return dpCatalogTenant(perResource, r.tenantID)
}

func tenantIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Tenant UUID. Defaults to the provider's `tenant_id`.",
		Optional:            true, Computed: true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
			stringplanmodifier.RequiresReplace(),
		},
	}
}

// managedSkillsScopeNote is shared by every managed-skill resource's docs.
const managedSkillsScopeNote = "\n\n~> The platform's built-in `ferentin.iac.*` roles do not hold the `skills:*` " +
	"scopes, so a service account that has only those roles is refused with 403. A tenant administrator holds " +
	"them, and can [add them to a service account](../guides/managed-skills.md#give-a-service-account-the-scopes). " +
	"The tenant must also have the skills feature on."

// addSkillsError is addSDKError with the two reasons a managed-skills write is
// refused with 403: the scope, and the tenant's skills feature being off.
func addSkillsError(diags *diag.Diagnostics, op, scope string, err error) {
	if errors.Is(err, adminapi.ErrForbidden) {
		diags.AddError(fmt.Sprintf("%s — insufficient permissions", op),
			fmt.Sprintf("Either the provider's client does not hold `%s`, or the tenant's skills feature is "+
				"off; the details below say which. The built-in `ferentin.iac.*` roles do not hold any "+
				"`skills:*` scope; the Distribute agent skills guide shows how to add them to a service account.\n\nDetails: %s", scope, err.Error()))
		return
	}
	addSDKError(diags, op, err)
}
