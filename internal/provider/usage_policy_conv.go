package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// toCreate builds the create body. Only what the config sets is sent; the
// platform's own defaults match the schema's.
func (m *UsagePolicyResourceModel) toCreate(ctx context.Context) (adminapi.UsagePolicyCreate, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := adminapi.UsagePolicyCreate{
		Name:     m.Name.ValueString(),
		Priority: int32(m.Priority.ValueInt64()),
		Scope:    gen.TokenQuotaPolicyCreateRequestScope(m.Scope.ValueString()),
	}
	setStringPtr(m.Description, &out.Description)
	setBoolPtr(m.Enabled, &out.Enabled)
	if v, ok := knownString(m.Action); ok {
		a := gen.TokenQuotaPolicyCreateRequestAction(v)
		out.Action = &a
	}
	if v, ok := knownString(m.CostTraffic); ok {
		c := gen.TokenQuotaPolicyCreateRequestCostTraffic(v)
		out.CostTraffic = &c
	}
	setInt32Ptr(m.PeriodAnchorDay, &out.PeriodAnchorDay)

	if t := m.TokenLimits; t != nil {
		out.TokenLimits = &gen.TokenLimitsRequest{
			TokensPerMinute: int32PtrFromTF(t.TokensPerMinute),
			TokensPerDay:    int64PtrFromTF(t.TokensPerDay),
			TokensPerMonth:  int64PtrFromTF(t.TokensPerMonth),
		}
	}
	if c := m.CostLimits; c != nil {
		out.CostLimits = &gen.CostLimitsRequest{
			CostPerMinute: float64PtrFromTF(c.CostPerMinute),
			CostPerDay:    float64PtrFromTF(c.CostPerDay),
			CostPerMonth:  float64PtrFromTF(c.CostPerMonth),
		}
	}
	if u := m.UnitLimits; u != nil {
		units, d := u.toSDK()
		diags.Append(d...)
		out.UnitLimits = units
	}

	// Diagnostics appended unconditionally: a criteria block that failed to
	// convert yields no entries, and sending none would make the policy apply
	// to every caller in the tenant.
	crits, d := criteriaListToOpaque(m.Criteria)
	diags.Append(d...)
	if len(crits) > 0 {
		out.Criteria = &crits
	}

	if e := m.EdgeTargets; e != nil {
		out.EdgeTargets = &gen.EdgeTargetsRequest{
			PublicEdge: boolPtrFromTF(e.PublicEdge),
			SiteIds:    stringListPtrFromTF(ctx, e.SiteIDs),
		}
	}
	return out, diags
}

// toUpdate builds the update body as the WHOLE desired state. The platform's
// update leaves out-of-body fields alone, so a field the config dropped is sent
// in the form that clears it: an empty description, an empty limits object, an
// empty criteria list, an empty edge_targets. Clearing token limits and
// criteria this way needs ferentin-platform 7e0d4a1aa and 6aa4eb85a; an older
// platform keeps them, and the apply then reports an inconsistent result.
//
// alert_config is never sent, so alerts set in the console are kept.
func (m *UsagePolicyResourceModel) toUpdate(ctx context.Context, prior *UsagePolicyResourceModel) (adminapi.UsagePolicyUpdate, diag.Diagnostics) {
	var diags diag.Diagnostics
	name := m.Name.ValueString()
	priority := int32(m.Priority.ValueInt64())
	scope := gen.TokenQuotaPolicyUpdateRequestScope(m.Scope.ValueString())
	description := ""
	if v, ok := knownString(m.Description); ok {
		description = v
	}
	out := adminapi.UsagePolicyUpdate{
		Name:        &name,
		Priority:    &priority,
		Scope:       &scope,
		Description: &description,
	}
	setBoolPtr(m.Enabled, &out.Enabled)
	if v, ok := knownString(m.Action); ok {
		a := gen.TokenQuotaPolicyUpdateRequestAction(v)
		out.Action = &a
	}
	if v, ok := knownString(m.CostTraffic); ok {
		c := gen.TokenQuotaPolicyUpdateRequestCostTraffic(v)
		out.CostTraffic = &c
	}
	setInt32Ptr(m.PeriodAnchorDay, &out.PeriodAnchorDay)

	out.TokenLimits = &gen.TokenQuotaUpdateTokenLimitsRequest{}
	if t := m.TokenLimits; t != nil {
		out.TokenLimits.TokensPerMinute = int32PtrFromTF(t.TokensPerMinute)
		out.TokenLimits.TokensPerDay = int64PtrFromTF(t.TokensPerDay)
		out.TokenLimits.TokensPerMonth = int64PtrFromTF(t.TokensPerMonth)
	}
	out.CostLimits = &gen.TokenQuotaUpdateCostLimitsRequest{}
	if c := m.CostLimits; c != nil {
		out.CostLimits.CostPerMinute = float64PtrFromTF(c.CostPerMinute)
		out.CostLimits.CostPerDay = float64PtrFromTF(c.CostPerDay)
		out.CostLimits.CostPerMonth = float64PtrFromTF(c.CostPerMonth)
	}

	switch {
	case m.UnitLimits != nil:
		units, d := m.UnitLimits.toSDK()
		diags.Append(d...)
		out.UnitLimits = units
	case prior != nil && prior.UnitLimits != nil:
		// The platform requires the connection and pool on unit_limits, and
		// reads one with no limit as "clear". Name the ones being cleared.
		cleared := &UsagePolicyUnitLimitsModel{
			MCPInstanceID: prior.UnitLimits.MCPInstanceID,
			Pool:          prior.UnitLimits.Pool,
		}
		units, d := cleared.toSDK()
		diags.Append(d...)
		out.UnitLimits = units
	}

	crits, d := criteriaListToOpaque(m.Criteria)
	diags.Append(d...)
	if crits == nil {
		crits = []map[string]interface{}{}
	}
	out.Criteria = &crits

	out.EdgeTargets = &gen.TokenQuotaUpdateEdgeTargetsRequest{}
	if e := m.EdgeTargets; e != nil {
		out.EdgeTargets.PublicEdge = boolPtrFromTF(e.PublicEdge)
		out.EdgeTargets.SiteIds = stringListPtrFromTF(ctx, e.SiteIDs)
	}
	return out, diags
}

func (u *UsagePolicyUnitLimitsModel) toSDK() (*gen.UsageUnitLimitsRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	id, err := parseUUID(u.MCPInstanceID.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("unit_limits").AtName("mcp_instance_id"), "Not a UUID",
			"mcp_instance_id must be the UUID of an MCP server connection: `ferentin_mcp_server.<name>.server_id`.")
		return nil, diags
	}
	return &gen.UsageUnitLimitsRequest{
		McpInstanceId:  id,
		Pool:           u.Pool.ValueString(),
		UnitsPerMinute: float64PtrFromTF(u.UnitsPerMinute),
		UnitsPerDay:    float64PtrFromTF(u.UnitsPerDay),
		UnitsPerMonth:  float64PtrFromTF(u.UnitsPerMonth),
	}, diags
}

// usagePolicyToModel maps a platform response to state. Empty blocks read as
// absent, matching what the config must say for the same stored policy.
func usagePolicyToModel(tenantID string, p *adminapi.UsagePolicy) UsagePolicyResourceModel {
	policyID := ""
	if p.Id != nil {
		policyID = p.Id.String()
	}
	m := UsagePolicyResourceModel{
		ID:              types.StringValue(tenantID + "/" + policyID),
		TenantID:        types.StringValue(tenantID),
		PolicyID:        types.StringValue(policyID),
		Name:            strPtrToTF(p.Name),
		Description:     nonEmptyStrPtrToTF(p.Description),
		Priority:        int32PtrToTF(p.Priority),
		Enabled:         boolPtrOrDefault(p.Enabled),
		Scope:           strPtrToTF(p.Scope),
		Action:          strPtrToTF(p.Action),
		CostTraffic:     strPtrToTF(p.CostTraffic),
		PeriodAnchorDay: int32PtrToTF(p.PeriodAnchorDay),
		Criteria:        criteriaListFromSDK(p.Criteria),

		Version:           int64PtrToTF(p.Version),
		CreatedAt:         timePtrToTF(p.CreatedAt),
		CreatedBy:         strPtrToTF(p.CreatedBy),
		UpdatedAt:         timePtrToTF(p.UpdatedAt),
		UpdatedBy:         strPtrToTF(p.UpdatedBy),
		ManagedBy:         enumPtrToTF(p.ManagedBy),
		ManagedByClientID: strPtrToTF(p.ManagedByClientId),
		ManagedByModule:   strPtrToTF(p.ManagedByModule),
		LastModifiedBy:    enumPtrToTF(p.LastModifiedBy),
	}
	// A policy written before cost_traffic / period_anchor_day existed may omit
	// them; they mean the defaults.
	if m.CostTraffic.IsNull() {
		m.CostTraffic = types.StringValue("llm")
	}
	if m.PeriodAnchorDay.IsNull() {
		m.PeriodAnchorDay = types.Int64Value(1)
	}

	if t := p.TokenLimits; t != nil && (t.TokensPerMinute != nil || t.TokensPerDay != nil || t.TokensPerMonth != nil) {
		m.TokenLimits = &UsagePolicyTokenLimitsModel{
			TokensPerMinute: int32PtrToTF(t.TokensPerMinute),
			TokensPerDay:    int64PtrToTF(t.TokensPerDay),
			TokensPerMonth:  int64PtrToTF(t.TokensPerMonth),
		}
	}
	if c := p.CostLimits; c != nil && (c.CostPerMinute != nil || c.CostPerDay != nil || c.CostPerMonth != nil) {
		m.CostLimits = &UsagePolicyCostLimitsModel{
			CostPerMinute: float64PtrToTF(c.CostPerMinute),
			CostPerDay:    float64PtrToTF(c.CostPerDay),
			CostPerMonth:  float64PtrToTF(c.CostPerMonth),
		}
	}
	if u := p.UnitLimits; u != nil && u.McpInstanceId != nil && u.Pool != nil {
		m.UnitLimits = &UsagePolicyUnitLimitsModel{
			MCPInstanceID:  types.StringValue(u.McpInstanceId.String()),
			Pool:           types.StringValue(*u.Pool),
			UnitsPerMinute: float64PtrToTF(u.UnitsPerMinute),
			UnitsPerDay:    float64PtrToTF(u.UnitsPerDay),
			UnitsPerMonth:  float64PtrToTF(u.UnitsPerMonth),
		}
	}
	if e := p.EdgeTargets; e != nil && (e.PublicEdge != nil || e.SiteIds != nil) {
		m.EdgeTargets = &UsagePolicyEdgeTargetsModel{
			PublicEdge: boolPtrOrDefault(e.PublicEdge),
			SiteIDs:    stringSliceToList(e.SiteIds),
		}
	}
	return m
}

func int32PtrFromTF(v types.Int64) *int32 {
	var out *int32
	setInt32Ptr(v, &out)
	return out
}

func int64PtrFromTF(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := v.ValueInt64()
	return &i
}

func float64PtrFromTF(v types.Float64) *float64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	f := v.ValueFloat64()
	return &f
}

func float64PtrToTF(p *float64) types.Float64 {
	if p == nil {
		return types.Float64Null()
	}
	return types.Float64Value(*p)
}

func boolPtrFromTF(v types.Bool) *bool {
	var out *bool
	setBoolPtr(v, &out)
	return out
}

func stringListPtrFromTF(ctx context.Context, l types.List) *[]string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	s := stringListToSDK(ctx, l)
	return &s
}

// nonEmptyStrPtrToTF reads "" as null: clearing a description sends "", which
// the platform stores and echoes, and the config that asked for it has none.
func nonEmptyStrPtrToTF(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}
