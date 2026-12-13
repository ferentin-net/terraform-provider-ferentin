package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

func scopeStrings(vals ...string) types.List {
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

func scopeActions(vals ...string) types.Set {
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	return types.SetValueMust(types.StringType, elems)
}

func emptyMatch() *MCPPolicyScopeMatchModel {
	n := types.ListNull(types.StringType)
	return &MCPPolicyScopeMatchModel{Paths: n, FolderIDs: n, ItemIDs: n, PageIDs: n, Names: n, ChannelIDs: n,
		ChannelTypes: n, Objects: n}
}

func nullExcept() MCPPolicyScopeExceptModel {
	n := types.ListNull(types.StringType)
	return MCPPolicyScopeExceptModel{Paths: n, FolderIDs: n, ItemIDs: n, PageIDs: n, Names: n, ChannelIDs: n}
}

func driveRule() MCPPolicyScopeRuleModel {
	m := emptyMatch()
	m.Paths = scopeStrings("My Drive/Customers/customer_*/**")
	e := nullExcept()
	e.Paths = scopeStrings("**/*_legal/**")
	return MCPPolicyScopeRuleModel{
		Connector: types.StringValue("google-drive"), Type: types.StringValue("folder"),
		Actions: scopeActions("search", "read"), Match: m, Except: []MCPPolicyScopeExceptModel{e},
		RemoveFields: types.ListNull(types.StringType),
	}
}

func salesforceRule() MCPPolicyScopeRuleModel {
	m := emptyMatch()
	m.Objects = scopeStrings("Account")
	m.Where = []MCPPolicyScopeWhereModel{
		{Field: types.StringValue("Account.Type"), Op: types.StringValue("equals"),
			Value: types.StringValue(`"Customer"`), Values: types.StringNull()},
		{Field: types.StringValue("Account.NumberOfEmployees"), Op: types.StringValue("in"),
			Value: types.StringNull(), Values: types.StringValue(`[10,20]`)},
	}
	return MCPPolicyScopeRuleModel{
		Connector: types.StringValue("salesforce"), Type: types.StringValue("record"),
		Actions: scopeActions("read"), Match: m, RemoveFields: scopeStrings("Account.AnnualRevenue"),
	}
}

// The wire form is the API's rule shape: actions sorted, a where value sent
// raw (not as a JSON string), values as a list, and keys a rule does not set
// left off.
func TestResourceScopesToSDK_WireShape(t *testing.T) {
	rules, diags := resourceScopesToSDK([]MCPPolicyScopeRuleModel{driveRule(), salesforceRule()})
	if diags.HasError() {
		t.Fatalf("toSDK: %v", diags)
	}
	raw, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"actions":["read","search"],"connector":"google-drive",` +
		`"except":[{"paths":["**/*_legal/**"]}],"match":{"paths":["My Drive/Customers/customer_*/**"]},"type":"folder"},` +
		`{"actions":["read"],"connector":"salesforce","match":{"objects":["Account"],"where":[` +
		`{"field":"Account.Type","op":"equals","value":"Customer"},` +
		`{"field":"Account.NumberOfEmployees","op":"in","values":[10,20]}]},` +
		`"remove_fields":["Account.AnnualRevenue"],"type":"record"}]`
	if string(raw) != want {
		t.Errorf("wire form\n got %s\nwant %s", raw, want)
	}
}

func TestResourceScopesToSDK_BadConditionJSON(t *testing.T) {
	r := salesforceRule()
	r.Match.Where = []MCPPolicyScopeWhereModel{{Field: types.StringValue("Type"), Op: types.StringValue("equals"),
		Value: types.StringValue(`Customer`), Values: types.StringNull()}}
	if _, diags := resourceScopesToSDK([]MCPPolicyScopeRuleModel{r}); !diags.HasError() {
		t.Error("a value that is not JSON must be an error, not an omitted condition")
	}
	r.Match.Where[0].Value = types.StringValue(`["Customer"]`)
	if _, diags := resourceScopesToSDK([]MCPPolicyScopeRuleModel{r}); !diags.HasError() {
		t.Error("a list in value must be an error: equals takes one value")
	}
}

// An update restates resource_scopes as [] when the config has none, so a rule
// set in the console is cleared rather than kept; the update keeps an omitted
// field. A create leaves it off.
func TestMCPPolicyToWrite_RestatesResourceScopes(t *testing.T) {
	m := MCPPolicyResourceModel{
		Name: types.StringValue("p"), Description: types.StringNull(), ProviderInstances: types.ListNull(types.StringType),
		Effect: &MCPPolicyEffectModel{Type: types.StringValue("allow")},
	}
	w, diags := m.toWrite(context.Background())
	if diags.HasError() {
		t.Fatalf("toWrite: %v", diags)
	}
	raw, _ := json.Marshal(adminapi.MCPPolicyUpdate{ResourceScopes: w.resourceScopes})
	if !strings.Contains(string(raw), `"resource_scopes":[]`) {
		t.Errorf("update body %s does not clear resource_scopes", raw)
	}
	if w.resourceScopes == nil || len(*w.resourceScopes) != 0 {
		t.Errorf("resourceScopes = %v, want an empty list", w.resourceScopes)
	}
}

// Read maps the stored rules back so an import, or a console edit, lands in
// state in the shape the config writes, and stored_resource_scopes does not
// move when the platform returns actions in another order.
func TestResourceScopesFromSDK_RoundTripAndStableStoredForm(t *testing.T) {
	rules, _ := resourceScopesToSDK([]MCPPolicyScopeRuleModel{driveRule(), salesforceRule()})
	back, stored := resourceScopesFromSDK(rules)
	again, _ := resourceScopesToSDK(back)
	a, _ := json.Marshal(rules)
	b, _ := json.Marshal(again)
	if string(a) != string(b) {
		t.Errorf("round trip changed the rules\nfirst  %s\nsecond %s", a, b)
	}
	if got := back[1].Match.Where[0].Value.ValueString(); got != `"Customer"` {
		t.Errorf("where value = %s, want the JSON string jsonencode writes", got)
	}

	reordered := *rules
	reordered[0].Actions = &[]gen.McpResourceScopeRuleActions{"search", "read"}
	_, stored2 := resourceScopesFromSDK(&reordered)
	if !stored.Equal(stored2) {
		t.Errorf("stored form moved with action order: %s vs %s", stored.ValueString(), stored2.ValueString())
	}

	none, storedNone := resourceScopesFromSDK(nil)
	if none != nil || storedNone.ValueString() != "[]" {
		t.Errorf("no rules: %v, %s", none, storedNone)
	}
}

func TestReconcileResourceScopes(t *testing.T) {
	configured := []MCPPolicyScopeRuleModel{driveRule()}
	platform := []MCPPolicyScopeRuleModel{salesforceRule()}
	prior := MCPPolicyResourceModel{ResourceScopes: configured, StoredResourceScopes: types.StringValue(`[1]`)}

	same := MCPPolicyResourceModel{ResourceScopes: platform, StoredResourceScopes: types.StringValue(`[1]`)}
	if got := reconcileResourceScopes(prior, same); got[0].Connector.ValueString() != "google-drive" {
		t.Error("an unchanged stored form must keep the configured spelling")
	}
	edited := MCPPolicyResourceModel{ResourceScopes: platform, StoredResourceScopes: types.StringValue(`[2]`)}
	if got := reconcileResourceScopes(prior, edited); got[0].Connector.ValueString() != "salesforce" {
		t.Error("a console edit must show up as the stored form")
	}
	imported := MCPPolicyResourceModel{StoredResourceScopes: types.StringNull()}
	if got := reconcileResourceScopes(imported, edited); got[0].Connector.ValueString() != "salesforce" {
		t.Error("an import has no configured spelling: take the stored form")
	}
}

func TestMCPPolicyValidateConfig_ResourceScopes(t *testing.T) {
	ctx := context.Background()
	s := mcpPolicySchema(t)
	objType := s.Type().TerraformType(ctx).(tftypes.Object)
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	strs := func(vals ...string) tftypes.Value {
		elems := make([]tftypes.Value, len(vals))
		for i, v := range vals {
			elems[i] = str(v)
		}
		return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, elems)
	}
	nulls := func(o tftypes.Object, set map[string]tftypes.Value) tftypes.Value {
		vals := map[string]tftypes.Value{}
		for name, at := range o.AttributeTypes {
			vals[name] = tftypes.NewValue(at, nil)
		}
		for k, v := range set {
			vals[k] = v
		}
		return tftypes.NewValue(o, vals)
	}
	effectType := objType.AttributeTypes["effect"].(tftypes.Object)
	effect := func(typ string, denied ...string) tftypes.Value {
		set := map[string]tftypes.Value{"type": str(typ)}
		if len(denied) > 0 {
			set["denied_tools"] = strs(denied...)
		}
		return nulls(effectType, set)
	}
	scopesType := objType.AttributeTypes["resource_scopes"].(tftypes.List)
	ruleType := scopesType.ElementType.(tftypes.Object)
	matchType := ruleType.AttributeTypes["match"].(tftypes.Object)
	exceptType := ruleType.AttributeTypes["except"].(tftypes.List)
	whereType := matchType.AttributeTypes["where"].(tftypes.List)
	actionsType := ruleType.AttributeTypes["actions"].(tftypes.Set)
	rule := func(match map[string]tftypes.Value, extra map[string]tftypes.Value) tftypes.Value {
		set := map[string]tftypes.Value{
			"connector": str("google-drive"), "type": str("folder"),
			"actions": tftypes.NewValue(actionsType, []tftypes.Value{str("read")}),
			"match":   nulls(matchType, match),
		}
		for k, v := range extra {
			set[k] = v
		}
		return tftypes.NewValue(scopesType, []tftypes.Value{nulls(ruleType, set)})
	}
	paths := map[string]tftypes.Value{"paths": strs("My Drive/Customers/**")}
	except := tftypes.NewValue(exceptType, []tftypes.Value{
		nulls(exceptType.ElementType.(tftypes.Object), map[string]tftypes.Value{"paths": strs("**/*_legal/**")})})
	where := func(op, value, values string) map[string]tftypes.Value {
		w := map[string]tftypes.Value{"field": str("Account.Type"), "op": str(op)}
		if value != "" {
			w["value"] = str(value)
		}
		if values != "" {
			w["values"] = str(values)
		}
		return map[string]tftypes.Value{"objects": strs("Account"),
			"where": tftypes.NewValue(whereType, []tftypes.Value{nulls(whereType.ElementType.(tftypes.Object), w)})}
	}
	instance := strs("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	targetsType := objType.AttributeTypes["targets"].(tftypes.List)
	targets := tftypes.NewValue(targetsType, []tftypes.Value{tftypes.NewValue(targetsType.ElementType,
		map[string]tftypes.Value{"kind": str("host"), "values": strs("mcp.example.com")})})

	cases := []struct {
		name    string
		attrs   map[string]tftypes.Value
		wantErr string
	}{
		{"allow with rules", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(paths, map[string]tftypes.Value{"except": except})}, ""},
		{"deny with rules", map[string]tftypes.Value{"effect": effect("deny"), "provider_instances": instance,
			"resource_scopes": rule(paths, nil)}, ""},
		{"deny with except", map[string]tftypes.Value{"effect": effect("deny"), "provider_instances": instance,
			"resource_scopes": rule(paths, map[string]tftypes.Value{"except": except})}, "cannot carry except"},
		{"deny with remove_fields", map[string]tftypes.Value{"effect": effect("deny"), "provider_instances": instance,
			"resource_scopes": rule(paths, map[string]tftypes.Value{"remove_fields": strs("Account.AnnualRevenue")})},
			"cannot carry remove_fields"},
		{"deny with rules and tools", map[string]tftypes.Value{"effect": effect("deny", "delete_file"),
			"provider_instances": instance, "resource_scopes": rule(paths, nil)}, "cannot also name tools"},
		{"rules with targets", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"targets": targets, "resource_scopes": rule(paths, nil)}, "cannot name device targets"},
		{"rules without servers", map[string]tftypes.Value{"effect": effect("allow"),
			"targets": targets, "resource_scopes": rule(paths, nil)}, "must name provider_instances"},
		{"equals with value", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("equals", `"Customer"`, ""), nil)}, ""},
		{"equals with values", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("equals", "", `["Customer"]`), nil)}, "equals and not_equals take value"},
		{"in with values", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("in", "", `["Customer"]`), nil)}, ""},
		{"in with value", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("in", `"Customer"`, ""), nil)}, "in and not_in take values"},
		// review: a bad value fails the plan, not the apply
		{"value that is not JSON", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("equals", `Customer`, ""), nil)}, "Invalid JSON"},
		{"value that is an object", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("equals", `{"a":1}`, ""), nil)}, "Wrong JSON shape"},
		{"values holding null", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": rule(where("in", "", `["Customer", null]`), nil)}, "Wrong JSON shape"},
		// review: an unknown anywhere (a module variable, a deferred data source) is skipped, never an error
		{"unknown rules", map[string]tftypes.Value{"effect": effect("allow"), "provider_instances": instance,
			"resource_scopes": tftypes.NewValue(scopesType, tftypes.UnknownValue)}, ""},
		{"unknown match", map[string]tftypes.Value{"effect": effect("deny"), "provider_instances": instance,
			"resource_scopes": tftypes.NewValue(scopesType, []tftypes.Value{nulls(ruleType, map[string]tftypes.Value{
				"connector": str("google-drive"), "type": str("folder"),
				"actions": tftypes.NewValue(actionsType, []tftypes.Value{str("read")}),
				"match":   tftypes.NewValue(matchType, tftypes.UnknownValue)})})}, ""},
		{"unknown except", map[string]tftypes.Value{"effect": effect("deny"), "provider_instances": instance,
			"resource_scopes": rule(paths, map[string]tftypes.Value{"except": tftypes.NewValue(exceptType, tftypes.UnknownValue)})}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attrs := map[string]tftypes.Value{"name": str("p")}
			for k, v := range tc.attrs {
				attrs[k] = v
			}
			resp := &resource.ValidateConfigResponse{}
			(&MCPPolicyResource{}).ValidateConfig(ctx, resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: s, Raw: endpointRuleValue(t, s, attrs)},
			}, resp)
			errs := resp.Diagnostics.Errors()
			if tc.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("unexpected errors: %v", errs)
				}
				return
			}
			found := false
			for _, e := range errs {
				if strings.Contains(e.Summary(), tc.wantErr) {
					found = true
				}
			}
			if !found {
				t.Errorf("errors %v do not contain %q", errs, tc.wantErr)
			}
		})
	}
}

// A write that adds or changes rules in a tenant without the
// data_access_controls feature is refused 400 (ferentin-platform 02d281418).
// The diagnostic names resource_scopes and says how to clear the rules; any
// other error keeps addSDKError's handling.
func TestAddMCPPolicyWriteError_dataAccessControlsNotEnabled(t *testing.T) {
	body := `{"status":400,"code":"data_access_controls_not_enabled","fieldErrors":{"resource_scopes":` +
		`"data_access_controls_not_enabled: Data Access Controls is not enabled for this tenant."}}`
	var diags diag.Diagnostics
	addMCPPolicyWriteError(&diags, "Failed to update MCP policy",
		fmt.Errorf("update: %w", &adminapi.HTTPError{Status: 400, Body: body}))
	errs := diags.Errors()
	if len(errs) != 1 {
		t.Fatalf("want 1 error, got %v", errs)
	}
	if !strings.Contains(errs[0].Summary(), "Data Access Controls not enabled") ||
		!strings.Contains(errs[0].Detail(), "Removing resource_scopes") {
		t.Errorf("unexpected diagnostic: %s / %s", errs[0].Summary(), errs[0].Detail())
	}
	if wp, ok := errs[0].(diag.DiagnosticWithPath); !ok || !wp.Path().Equal(path.Root("resource_scopes")) {
		t.Errorf("diagnostic not on resource_scopes: %#v", errs[0])
	}

	for _, err := range []error{
		&adminapi.HTTPError{Status: 400, Body: `{"code":"resource_scopes_not_enforced"}`},
		&adminapi.HTTPError{Status: 403, Body: `{"code":"data_access_controls_not_enabled"}`},
	} {
		var other diag.Diagnostics
		addMCPPolicyWriteError(&other, "Failed to create MCP policy", err)
		if e := other.Errors(); len(e) != 1 || strings.Contains(e[0].Summary(), "Data Access Controls") {
			t.Errorf("%v: want the generic error, got %v", err, e)
		}
	}
}
