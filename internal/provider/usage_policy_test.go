package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

const usageServerID = "7d4f1b2a-3c5e-4a6b-8c9d-0e1f2a3b4c5d"

func usagePolicySchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&UsagePolicyResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema: %v", resp.Diagnostics)
	}
	return resp.Schema
}

// usageNested builds a value of the nested object attribute `name`, with the
// given attributes set and every other one null.
func usageNested(t *testing.T, s rschema.Schema, name string, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	typ := s.Type().TerraformType(context.Background()).(tftypes.Object).AttributeTypes[name].(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for attr, at := range typ.AttributeTypes {
		if v, ok := set[attr]; ok {
			vals[attr] = v
		} else {
			vals[attr] = tftypes.NewValue(at, nil)
		}
	}
	return tftypes.NewValue(typ, vals)
}

func TestUsagePolicyValidateConfig(t *testing.T) {
	s := usagePolicySchema(t)
	num := func(f float64) tftypes.Value { return tftypes.NewValue(tftypes.Number, f) }
	base := func() map[string]tftypes.Value {
		return map[string]tftypes.Value{
			"name":     tftypes.NewValue(tftypes.String, "cap"),
			"priority": num(10),
			"scope":    tftypes.NewValue(tftypes.String, "USER"),
		}
	}
	siteList := func(ids ...string) tftypes.Value {
		vals := make([]tftypes.Value, len(ids))
		for i, id := range ids {
			vals[i] = tftypes.NewValue(tftypes.String, id)
		}
		return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, vals)
	}

	alerts := func(enabled any) tftypes.Value {
		return usageNested(t, s, "alert_config", map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, enabled)})
	}
	perMonth := usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_month": num(1000)})
	const neverRaised = "These alerts can never be raised"

	cases := []struct {
		name     string
		attrs    map[string]tftypes.Value
		wantErr  string
		wantWarn string
	}{
		{
			name:     "alerts on a monthly limit",
			attrs:    map[string]tftypes.Value{"token_limits": perMonth, "alert_config": alerts(true)},
			wantWarn: neverRaised,
		},
		{
			name: "alerts on a policy for edge sites only",
			attrs: map[string]tftypes.Value{
				"token_limits": usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_day": num(1000)}),
				"edge_targets": usageNested(t, s, "edge_targets", map[string]tftypes.Value{"site_ids": siteList("nyc-1")}),
				"alert_config": alerts(true),
			},
			wantWarn: neverRaised,
		},
		{
			name:    "alert_config without enabled",
			attrs:   map[string]tftypes.Value{"token_limits": perMonth, "alert_config": usageNested(t, s, "alert_config", nil)},
			wantErr: "enabled is required",
		},
		{
			name:  "alerts turned off on a monthly limit",
			attrs: map[string]tftypes.Value{"token_limits": perMonth, "alert_config": alerts(false)},
		},
		{
			name:  "alerts not known yet on a monthly limit",
			attrs: map[string]tftypes.Value{"token_limits": perMonth, "alert_config": alerts(tftypes.UnknownValue)},
		},
		{
			name: "alerts on a daily token limit",
			attrs: map[string]tftypes.Value{
				"token_limits": usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_day": num(1000)}),
				"alert_config": alerts(true),
			},
		},
		{
			name: "alerts on daily model spend, with the default cost_traffic",
			attrs: map[string]tftypes.Value{
				"cost_limits":  usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(5)}),
				"alert_config": alerts(true),
			},
		},
		{
			name: "alerts on daily MCP spend",
			attrs: map[string]tftypes.Value{
				"cost_traffic": tftypes.NewValue(tftypes.String, "mcp"),
				"cost_limits":  usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(5)}),
				"alert_config": alerts(true),
			},
			wantWarn: neverRaised,
		},
		{name: "no limit block at all", wantErr: "No limit set"},
		{
			name:  "a token limit",
			attrs: map[string]tftypes.Value{"token_limits": usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_day": num(1000)})},
		},
		{
			name:    "an empty token_limits block",
			attrs:   map[string]tftypes.Value{"token_limits": usageNested(t, s, "token_limits", nil)},
			wantErr: "No limit set",
		},
		{
			name: "an empty cost_limits block beside a real token limit",
			attrs: map[string]tftypes.Value{
				"token_limits": usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_day": num(1000)}),
				"cost_limits":  usageNested(t, s, "cost_limits", nil),
			},
			wantErr: "No limit set",
		},
		{
			name: "a unit limit whose value is not known yet still plans",
			attrs: map[string]tftypes.Value{"unit_limits": usageNested(t, s, "unit_limits", map[string]tftypes.Value{
				"mcp_instance_id": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"pool":            tftypes.NewValue(tftypes.String, "credits"),
				"units_per_month": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
			})},
		},
		{
			name: "MCP_INSTANCE with token limits",
			attrs: map[string]tftypes.Value{
				"scope":        tftypes.NewValue(tftypes.String, "MCP_INSTANCE"),
				"token_limits": usageNested(t, s, "token_limits", map[string]tftypes.Value{"tokens_per_day": num(1000)}),
			},
			wantErr: "Token limits on an MCP_INSTANCE policy",
		},
		{
			name: "MCP_INSTANCE with dollar limits and the default cost_traffic",
			attrs: map[string]tftypes.Value{
				"scope":       tftypes.NewValue(tftypes.String, "MCP_INSTANCE"),
				"cost_limits": usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(5)}),
			},
			wantErr: "Model spend on an MCP_INSTANCE policy",
		},
		{
			name: "MCP_INSTANCE with MCP dollar limits",
			attrs: map[string]tftypes.Value{
				"scope":        tftypes.NewValue(tftypes.String, "MCP_INSTANCE"),
				"cost_traffic": tftypes.NewValue(tftypes.String, "mcp"),
				"cost_limits":  usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(5)}),
			},
		},
		{
			name: "edge_targets naming nowhere",
			attrs: map[string]tftypes.Value{
				"cost_limits":  usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(50)}),
				"edge_targets": usageNested(t, s, "edge_targets", map[string]tftypes.Value{"public_edge": tftypes.NewValue(tftypes.Bool, false)}),
			},
			wantErr: "edge_targets targets nothing",
		},
		{
			name: "edge_targets naming a site",
			attrs: map[string]tftypes.Value{
				"cost_limits":  usageNested(t, s, "cost_limits", map[string]tftypes.Value{"cost_per_day": num(50)}),
				"edge_targets": usageNested(t, s, "edge_targets", map[string]tftypes.Value{"site_ids": siteList("nyc-1")}),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attrs := base()
			for k, v := range tc.attrs {
				attrs[k] = v
			}
			resp := &resource.ValidateConfigResponse{}
			(&UsagePolicyResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: s, Raw: endpointRuleValue(t, s, attrs)},
			}, resp)
			warned := ""
			for _, w := range resp.Diagnostics.Warnings() {
				warned += w.Summary()
			}
			if warned != tc.wantWarn {
				t.Errorf("warnings = %q, want %q", warned, tc.wantWarn)
			}
			errs := resp.Diagnostics.Errors()
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			for _, e := range errs {
				if strings.Contains(e.Summary(), tc.wantErr) {
					return
				}
			}
			t.Fatalf("errors %v do not contain %q", errs, tc.wantErr)
		})
	}
}

// One fully populated policy, so a typo'd field in the mapper fails here.
func TestUsagePolicyToModel_RoundTrip(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	id := mustParseUUID(t, "5f1c2a3b-4d5e-4f60-8a7b-9c0d1e2f3a4b")
	server := mustParseUUID(t, usageServerID)
	managed := gen.TokenQuotaPolicyResponseManagedBy("iac")
	pol := &adminapi.UsagePolicy{
		Id:              &id,
		Name:            strPtr("lusha-credits"),
		Description:     strPtr(""),
		Priority:        int32Ptr(10),
		Enabled:         boolPtr(true),
		Scope:           strPtr("MCP_INSTANCE"),
		Action:          strPtr("ENFORCE"),
		CostTraffic:     strPtr("both"),
		PeriodAnchorDay: int32Ptr(15),
		TokenLimits:     &gen.TokenLimitsResponse{},
		CostLimits:      &gen.CostLimitsResponse{CostPerMonth: float64Ptr(12345678.91)},
		UnitLimits: &gen.UnitLimits{McpInstanceId: &server, Pool: strPtr("credits"),
			UnitsPerMonth: float64Ptr(123456789)},
		EdgeTargets: &gen.EdgeTargetsResponse{PublicEdge: boolPtr(true)},
		AlertConfig: &gen.TokenQuotaAlertConfigDto{Enabled: boolPtr(true), Thresholds: &[]int32{100, 80, 80}},
		Version:     int64Ptr(3),
		CreatedAt:   &now,
		ManagedBy:   &managed,
	}
	m := usagePolicyToModel(fixtureTenantID, pol)

	if m.ID.ValueString() != fixtureTenantID+"/"+id.String() || m.PolicyID.ValueString() != id.String() {
		t.Errorf("ids = %q / %q", m.ID.ValueString(), m.PolicyID.ValueString())
	}
	if !m.Description.IsNull() {
		t.Errorf("an empty description must read as null, got %q", m.Description.ValueString())
	}
	if m.TokenLimits != nil {
		t.Errorf("token_limits with no limit must read as absent, got %+v", m.TokenLimits)
	}
	if m.CostLimits == nil || m.CostLimits.CostPerMonth.ValueFloat64() != 12345678.91 {
		t.Errorf("cost_limits = %+v (a float32 would read this back as 12345679)", m.CostLimits)
	}
	if m.UnitLimits == nil || m.UnitLimits.MCPInstanceID.ValueString() != usageServerID ||
		m.UnitLimits.UnitsPerMonth.ValueFloat64() != 123456789 || !m.UnitLimits.UnitsPerDay.IsNull() {
		t.Errorf("unit_limits = %+v", m.UnitLimits)
	}
	if m.EdgeTargets == nil || !m.EdgeTargets.PublicEdge.ValueBool() || !m.EdgeTargets.SiteIDs.IsNull() {
		t.Errorf("edge_targets = %+v", m.EdgeTargets)
	}
	if want := usageAlertConfigFromSDK(&gen.TokenQuotaAlertConfigDto{Enabled: boolPtr(true), Thresholds: &[]int32{80, 100}}); !m.AlertConfig.Equal(want) {
		t.Errorf("alert_config = %s, want %s (duplicates dropped, order ignored)", m.AlertConfig, want)
	}
	if m.CostTraffic.ValueString() != "both" || m.PeriodAnchorDay.ValueInt64() != 15 || m.Version.ValueInt64() != 3 {
		t.Errorf("cost_traffic %q anchor %d version %d", m.CostTraffic.ValueString(), m.PeriodAnchorDay.ValueInt64(), m.Version.ValueInt64())
	}
	if m.ManagedBy.ValueString() != "iac" || m.CreatedAt.ValueString() != now.Format(time.RFC3339Nano) {
		t.Errorf("managed_by %q created_at %q", m.ManagedBy.ValueString(), m.CreatedAt.ValueString())
	}
}

// A write replaces the stored alerts whole, so what the config leaves out has
// to go back with it, every channel field included.
func TestKeepUnsetAlerts(t *testing.T) {
	stored := &gen.TokenQuotaAlertConfigDto{Enabled: boolPtr(true), Thresholds: &[]int32{70},
		Channels: &[]gen.ChannelConfigDto{{Type: "webhook", Url: strPtr("https://hooks.example.com/a"), SecretRef: strPtr("vault:1")}}}

	cfg := &gen.TokenQuotaAlertConfigDto{Enabled: boolPtr(false)}
	keepUnsetAlerts(cfg, stored)
	if *cfg.Enabled || cfg.Thresholds != stored.Thresholds || cfg.Channels != stored.Channels {
		t.Errorf("got %+v, want enabled=false with the stored thresholds and channels", cfg)
	}

	cfg = &gen.TokenQuotaAlertConfigDto{Enabled: boolPtr(true), Thresholds: &[]int32{50}}
	keepUnsetAlerts(cfg, stored)
	if (*cfg.Thresholds)[0] != 50 {
		t.Errorf("thresholds = %v, want the configured 50", *cfg.Thresholds)
	}
	keepUnsetAlerts(cfg, nil) // no alerts stored yet
}

// A policy written before cost_traffic and period_anchor_day existed reads as
// their defaults, so importing it plans no change.
func TestUsagePolicyToModel_OldRowReadsAsDefaults(t *testing.T) {
	id := mustParseUUID(t, "5f1c2a3b-4d5e-4f60-8a7b-9c0d1e2f3a4b")
	m := usagePolicyToModel(fixtureTenantID, &adminapi.UsagePolicy{Id: &id, Name: strPtr("old")})
	if m.CostTraffic.ValueString() != "llm" || m.PeriodAnchorDay.ValueInt64() != 1 {
		t.Errorf("cost_traffic %q anchor %d", m.CostTraffic.ValueString(), m.PeriodAnchorDay.ValueInt64())
	}
	if !m.AlertConfig.IsNull() {
		t.Errorf("alert_config = %s, want null", m.AlertConfig)
	}
}

// An update sends the whole desired state: a field the config dropped goes in
// the form that clears it. Otherwise the platform keeps the old value and the
// apply ends in "Provider produced inconsistent result".
func TestUsagePolicyToUpdate_ClearsWhatTheConfigDropped(t *testing.T) {
	ctx := context.Background()
	plan := UsagePolicyResourceModel{
		Name:            types.StringValue("cap"),
		Description:     types.StringNull(),
		Priority:        types.Int64Value(10),
		Enabled:         types.BoolValue(true),
		Scope:           types.StringValue("USER"),
		Action:          types.StringValue("ENFORCE"),
		CostTraffic:     types.StringValue("llm"),
		PeriodAnchorDay: types.Int64Value(1),
		CostLimits:      &UsagePolicyCostLimitsModel{CostPerDay: types.Float64Value(50), CostPerMinute: types.Float64Null(), CostPerMonth: types.Float64Null()},
	}
	prior := &UsagePolicyResourceModel{
		UnitLimits: &UsagePolicyUnitLimitsModel{
			MCPInstanceID: types.StringValue(usageServerID),
			Pool:          types.StringValue("credits"),
			UnitsPerDay:   types.Float64Value(100),
		},
	}
	body, diags := plan.toUpdate(ctx, prior)
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}

	want := map[string]any{
		"description":  "",
		"token_limits": map[string]any{},
		"cost_limits":  map[string]any{"cost_per_day": 50.0},
		"criteria":     []any{},
		"edge_targets": map[string]any{},
		"unit_limits":  map[string]any{"mcp_instance_id": usageServerID, "pool": "credits"},
	}
	for k, w := range want {
		gotJSON, _ := json.Marshal(got[k])
		wantJSON, _ := json.Marshal(w)
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("%s = %s, want %s", k, gotJSON, wantJSON)
		}
	}
	if _, ok := got["alert_config"]; ok {
		t.Error("toUpdate must leave alert_config out: sent without the policy's channels, it clears them")
	}
}

// With no prior unit limits there is nothing to clear, and unit_limits is left
// out: the platform checks the card's pool whenever it is present.
func TestUsagePolicyToUpdate_NoUnitLimitsToClear(t *testing.T) {
	plan := UsagePolicyResourceModel{
		Name: types.StringValue("cap"), Priority: types.Int64Value(1), Scope: types.StringValue("USER"),
		TokenLimits: &UsagePolicyTokenLimitsModel{TokensPerDay: types.Int64Value(1000)},
	}
	body, diags := plan.toUpdate(context.Background(), &UsagePolicyResourceModel{})
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if body.UnitLimits != nil {
		t.Errorf("unit_limits = %+v, want absent", body.UnitLimits)
	}
	if body.TokenLimits == nil || body.TokenLimits.TokensPerDay == nil || *body.TokenLimits.TokensPerDay != 1000 {
		t.Errorf("token_limits = %+v", body.TokenLimits)
	}
}

// A create sends only what the config sets, and a large dollar limit goes on
// the wire exactly as written.
func TestUsagePolicyToCreate(t *testing.T) {
	plan := UsagePolicyResourceModel{
		Name:            types.StringValue("cap"),
		Description:     types.StringNull(),
		Priority:        types.Int64Value(5),
		Enabled:         types.BoolValue(true),
		Scope:           types.StringValue("SHARED"),
		Action:          types.StringValue("MONITOR"),
		CostTraffic:     types.StringValue("mcp"),
		PeriodAnchorDay: types.Int64Value(28),
		CostLimits:      &UsagePolicyCostLimitsModel{CostPerMonth: types.Float64Value(12345678.91)},
	}
	body, diags := plan.toCreate(context.Background())
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"cost_per_month":12345678.91`, `"scope":"SHARED"`, `"action":"MONITOR"`,
		`"cost_traffic":"mcp"`, `"period_anchor_day":28`} {
		if !strings.Contains(s, want) {
			t.Errorf("body %s lacks %s", s, want)
		}
	}
	for _, absent := range []string{`"token_limits"`, `"unit_limits"`, `"criteria"`, `"edge_targets"`, `"description"`, `"alert_config"`} {
		if strings.Contains(s, absent) {
			t.Errorf("body %s carries %s, which the config did not set", s, absent)
		}
	}
}

func float64Ptr(f float64) *float64 { return &f }
