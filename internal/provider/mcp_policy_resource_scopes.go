package provider

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// Data Access Controls (ferentin-platform#3559): `resource_scopes` narrows an
// MCP policy's connector servers (Google Drive, Notion, Slack, Salesforce,
// OneDrive, Box) to the folders, pages, channels or records its rules name. The
// attribute mirrors the API field: same name, same rule shape. Only `where`
// differs in form, because Terraform has no "any" type: a condition's value is
// a JSON string, as a criteria condition's is.
//
// The platform stores rules in canonical form (ids case-folded, Notion page ids
// dashed), so `resource_scopes` keeps the configured spelling and
// `stored_resource_scopes` carries the stored form, as `targets` and
// `stored_targets` do.

// The platform's caps (McpResourceScopes.MAX_RULES, MAX_CONDITIONS, MAX_VALUES).
const (
	mcpPolicyMaxScopeRules      = 32
	mcpPolicyMaxScopeConditions = 10
	mcpPolicyMaxScopeExcepts    = 10
	mcpPolicyMaxScopeValues     = 50
)

var (
	mcpScopeActions  = []string{"read", "search", "write"}
	mcpScopeWhereOps = []string{"equals", "not_equals", "in", "not_in"}
)

// MCPPolicyScopeRuleModel is one rule of resource_scopes.
type MCPPolicyScopeRuleModel struct {
	Connector    types.String                `tfsdk:"connector"`
	Type         types.String                `tfsdk:"type"`
	Actions      types.Set                   `tfsdk:"actions"`
	Match        *MCPPolicyScopeMatchModel   `tfsdk:"match"`
	Except       []MCPPolicyScopeExceptModel `tfsdk:"except"`
	RemoveFields types.List                  `tfsdk:"remove_fields"`
}

// MCPPolicyScopeMatchModel is a rule's match: its roots by key, its filters and
// (Salesforce) its record conditions. Which keys a connector takes is the
// platform's to say; GET .../mcp-policies/resource-scope-connectors lists them.
type MCPPolicyScopeMatchModel struct {
	Paths        types.List                 `tfsdk:"paths"`
	FolderIDs    types.List                 `tfsdk:"folder_ids"`
	ItemIDs      types.List                 `tfsdk:"item_ids"`
	PageIDs      types.List                 `tfsdk:"page_ids"`
	Names        types.List                 `tfsdk:"names"`
	ChannelIDs   types.List                 `tfsdk:"channel_ids"`
	ChannelTypes types.List                 `tfsdk:"channel_types"`
	Objects      types.List                 `tfsdk:"objects"`
	Where        []MCPPolicyScopeWhereModel `tfsdk:"where"`
}

// MCPPolicyScopeExceptModel is one except entry: roots taken out of the reach.
type MCPPolicyScopeExceptModel struct {
	Paths      types.List `tfsdk:"paths"`
	FolderIDs  types.List `tfsdk:"folder_ids"`
	ItemIDs    types.List `tfsdk:"item_ids"`
	PageIDs    types.List `tfsdk:"page_ids"`
	Names      types.List `tfsdk:"names"`
	ChannelIDs types.List `tfsdk:"channel_ids"`
}

// MCPPolicyScopeWhereModel is one Salesforce record condition.
type MCPPolicyScopeWhereModel struct {
	Field  types.String `tfsdk:"field"`
	Op     types.String `tfsdk:"op"`
	Value  types.String `tfsdk:"value"`
	Values types.String `tfsdk:"values"`
}

func scopeStringList(desc string) schema.ListAttribute {
	return schema.ListAttribute{
		MarkdownDescription: desc,
		Optional:            true,
		ElementType:         types.StringType,
		Validators: []validator.List{
			listvalidator.SizeBetween(1, mcpPolicyMaxScopeValues),
			listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
		},
	}
}

func scopeRootAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"paths": scopeStringList("`google-drive`, `onedrive`, `box`: folder path globs (`*` one segment, `**` " +
			"any depth). Drive paths start at the drive's name (`My Drive/...` or a shared drive's); OneDrive " +
			"paths start inside the drive (`Documents/...`) and Box paths inside All Files (`Customers/...`)."),
		"folder_ids": scopeStringList("`google-drive`, `box`: folder ids. A Box folder id is digits; `0` is All " +
			"Files."),
		"item_ids": scopeStringList("`onedrive`: item ids."),
		"page_ids": scopeStringList("`notion`: page ids, 32 hex digits with or without dashes."),
		"names":    scopeStringList("`slack`: channel name globs, such as `customer_*`."),
		"channel_ids": scopeStringList("`slack`: channel ids (`C...` or `G...`). A direct message is not a " +
			"channel."),
	}
}

// mcpPolicyResourceScopesSchema is the resource_scopes attribute.
func mcpPolicyResourceScopesSchema() schema.ListNestedAttribute {
	match := scopeRootAttributes()
	match["channel_types"] = schema.ListAttribute{
		MarkdownDescription: "`slack`: narrows every root of the rule to these channel types: " +
			"`public_channel`, `private_channel`.",
		Optional:    true,
		ElementType: types.StringType,
		Validators: []validator.List{
			listvalidator.SizeAtLeast(1),
			listvalidator.ValueStringsAre(stringvalidator.OneOf("public_channel", "private_channel")),
		},
	}
	match["objects"] = scopeStringList("`salesforce`: object API names, such as `Account`. Their records " +
		"are kept when they meet `where`.")
	match["where"] = schema.ListNestedAttribute{
		MarkdownDescription: "`salesforce`: conditions every kept record meets, ANDed. At most 10.",
		Optional:            true,
		Validators:          []validator.List{listvalidator.SizeBetween(1, mcpPolicyMaxScopeConditions)},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"field": schema.StringAttribute{
					MarkdownDescription: "A field path, such as `Account.Type` or `Region__c`.",
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"op": schema.StringAttribute{
					MarkdownDescription: "`equals`, `not_equals` (take `value`), `in` or `not_in` (take `values`).",
					Required:            true,
					Validators:          []validator.String{stringvalidator.OneOf(mcpScopeWhereOps...)},
				},
				"value": schema.StringAttribute{
					MarkdownDescription: "For `equals` and `not_equals`: one string, number or boolean, " +
						"JSON-encoded (`jsonencode(\"Customer\")`, `jsonencode(100)`).",
					Optional: true,
				},
				"values": schema.StringAttribute{
					MarkdownDescription: "For `in` and `not_in`: a JSON-encoded list of strings, numbers or " +
						"booleans (`jsonencode([\"Customer\", \"Partner\"])`).",
					Optional: true,
				},
			},
		},
	}
	return schema.ListNestedAttribute{
		MarkdownDescription: "**Data Access Controls**: narrow this policy's connector servers to the folders, " +
			"pages, channels or records the rules name. The cloud gateway enforces them on every tool call and " +
			"filters every search, list and history result. A rule reaches its roots and everything under them.\n\n" +
			"Only an `allow` or a `deny` carries them, on a policy that names `provider_instances` (servers of the " +
			"platform's catalog connectors, reached through the cloud gateway) and no `targets`. Every server must " +
			"have a rule for its connector. A `deny`'s rules refuse resources, so a deny with rules names no " +
			"tools, no `except` and no `remove_fields`. A policy with rules may use identity conditions only in " +
			"`criteria`.\n\n" +
			"A scope only narrows what the policy's servers reach: a broad policy without one does not widen it. " +
			"An `allow` with rules still grants its servers to everyone its `criteria` match, so give it " +
			"`criteria`. On a narrowed server, resources, prompts and completions are refused or listed empty: " +
			"only tool calls can be checked. Removing the attribute clears the policy's rules.\n\n" +
			"~> **Needs the Data Access Controls add-on.** Adding or changing rules needs the tenant feature " +
			"`data_access_controls`, which Ferentin turns on per tenant; without it the platform refuses the apply " +
			"(`data_access_controls_not_enabled`). Rules already stored stay enforced, and removing them, or an " +
			"apply that leaves them as stored, still works.\n\n" +
			"~> **When rules take effect.** The gateway reads a caller's rules from the policies matched when " +
			"their MCP token was issued. A new policy with rules, or a switch from `report_only` to `enforce`, " +
			"applies from each caller's next token; until then their calls run as before. Removing or widening " +
			"rules applies at once.\n\n" +
			"The platform stores rules in canonical form (ids case-folded, Notion page ids dashed). Terraform " +
			"keeps your spelling here and the platform's in `stored_resource_scopes`.\n\n" +
			"Which connectors, keys and tools there are: `GET /admin/tenants/{tenantId}/mcp-policies/" +
			"resource-scope-connectors`.",
		Optional:   true,
		Validators: []validator.List{listvalidator.SizeBetween(1, mcpPolicyMaxScopeRules)},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"connector": schema.StringAttribute{
					MarkdownDescription: "The connector the rule applies to: `google-drive`, `notion`, `slack`, " +
						"`salesforce`, `onedrive` or `box`. It applies to the policy's servers of that connector only.",
					Required:   true,
					Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"type": schema.StringAttribute{
					MarkdownDescription: "`folder` (google-drive, onedrive, box), `page` (notion), `channel` (slack), " +
						"`record` (salesforce).",
					Required:   true,
					Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"actions": schema.SetAttribute{
					MarkdownDescription: "What the rule allows, or on a `deny` refuses: `read`, `search`, `write`.",
					Required:            true,
					ElementType:         types.StringType,
					Validators: []validator.Set{
						setvalidator.SizeAtLeast(1),
						setvalidator.ValueStringsAre(stringvalidator.OneOf(mcpScopeActions...)),
					},
				},
				"match": schema.SingleNestedAttribute{
					MarkdownDescription: "The rule's roots by key. Each value is one root.",
					Required:            true,
					Attributes:          match,
				},
				"except": schema.ListNestedAttribute{
					MarkdownDescription: "Roots taken out of the reach, whatever the action. Every except of " +
						"every matching policy applies. Not on a `deny`, and not on a Salesforce rule. At most 10.",
					Optional:     true,
					Validators:   []validator.List{listvalidator.SizeBetween(1, mcpPolicyMaxScopeExcepts)},
					NestedObject: schema.NestedAttributeObject{Attributes: scopeRootAttributes()},
				},
				"remove_fields": schema.ListAttribute{
					MarkdownDescription: "`salesforce`: fields stripped from every record kept, such as " +
						"`Account.AnnualRevenue`. A field computed from one (a formula) must be listed too.",
					Optional:    true,
					ElementType: types.StringType,
					Validators: []validator.List{
						listvalidator.SizeBetween(1, mcpPolicyMaxScopeValues),
						listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
					},
				},
			},
		},
	}
}

func mcpPolicyStoredResourceScopesSchema() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Read-only. `resource_scopes` as the platform stores them, JSON-encoded in " +
			"canonical form. A console edit shows up as a change here and in `resource_scopes` on the next plan.",
		Computed: true,
	}
}

// ---- config to wire ----

func scopeList(v types.List) *[]string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	out := make([]string, 0, len(v.Elements()))
	for _, el := range v.Elements() {
		if s, ok := el.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			out = append(out, s.ValueString())
		}
	}
	return &out
}

func scopeSet(v types.Set) []string {
	out := []string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}
	for _, el := range v.Elements() {
		if s, ok := el.(types.String); ok && !s.IsNull() && !s.IsUnknown() {
			out = append(out, s.ValueString())
		}
	}
	sort.Strings(out)
	return out
}

func decodeScopeJSON(v types.String, at string, wantList bool) (any, bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return nil, false, diags
	}
	var decoded any
	dec := json.NewDecoder(strings.NewReader(v.ValueString()))
	// Numbers stay as written: a float64 would round an id above 2^53.
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil || dec.More() {
		diags.AddError("Invalid JSON in a resource_scopes condition",
			fmt.Sprintf("%s must be one JSON value (e.g. `jsonencode(\"Customer\")`).", at))
		return nil, false, diags
	}
	want := "one string, number or boolean"
	if wantList {
		want = "a list of strings, numbers or booleans"
	}
	ok := scopeScalar(decoded)
	if wantList {
		list, isList := decoded.([]any)
		ok = isList && len(list) > 0 && len(list) <= mcpPolicyMaxScopeValues
		for _, el := range list {
			ok = ok && scopeScalar(el)
		}
	}
	if !ok {
		diags.AddError("Wrong JSON shape in a resource_scopes condition", fmt.Sprintf("%s must be %s.", at, want))
		return nil, false, diags
	}
	return decoded, true, diags
}

// scopeScalar reports a JSON string, number or boolean: what a condition compares with.
func scopeScalar(v any) bool {
	switch v.(type) {
	case string, json.Number, bool:
		return true
	}
	return false
}

// resourceScopesToSDK is the wire form of the configured rules, never nil: an
// update restates the field, and [] clears it.
func resourceScopesToSDK(rules []MCPPolicyScopeRuleModel) (*[]gen.McpResourceScopeRule, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]gen.McpResourceScopeRule, 0, len(rules))
	for i, r := range rules {
		connector := gen.McpResourceScopeRuleConnector(r.Connector.ValueString())
		typ := gen.McpResourceScopeRuleType(r.Type.ValueString())
		actions := []gen.McpResourceScopeRuleActions{}
		for _, a := range scopeSet(r.Actions) {
			actions = append(actions, gen.McpResourceScopeRuleActions(a))
		}
		rule := gen.McpResourceScopeRule{Connector: &connector, Type: &typ, Actions: &actions}
		if r.Match != nil {
			m := gen.McpResourceScopeMatch{
				Paths: scopeList(r.Match.Paths), FolderIds: scopeList(r.Match.FolderIDs),
				ItemIds: scopeList(r.Match.ItemIDs), PageIds: scopeList(r.Match.PageIDs),
				Names: scopeList(r.Match.Names), ChannelIds: scopeList(r.Match.ChannelIDs),
				Objects: scopeList(r.Match.Objects),
			}
			if ct := scopeList(r.Match.ChannelTypes); ct != nil {
				types_ := make([]gen.McpResourceScopeMatchChannelTypes, 0, len(*ct))
				for _, t := range *ct {
					types_ = append(types_, gen.McpResourceScopeMatchChannelTypes(t))
				}
				m.ChannelTypes = &types_
			}
			if len(r.Match.Where) > 0 {
				conds := make([]gen.McpResourceScopeCondition, 0, len(r.Match.Where))
				for j, w := range r.Match.Where {
					at := fmt.Sprintf("resource_scopes[%d].match.where[%d]", i, j)
					field := w.Field.ValueString()
					op := gen.McpResourceScopeConditionOp(w.Op.ValueString())
					c := gen.McpResourceScopeCondition{Field: &field, Op: &op}
					if v, ok, d := decodeScopeJSON(w.Value, at+".value", false); ok {
						c.Value = v
					} else {
						diags.Append(d...)
					}
					if v, ok, d := decodeScopeJSON(w.Values, at+".values", true); ok {
						list := v.([]any)
						c.Values = &list
					} else {
						diags.Append(d...)
					}
					conds = append(conds, c)
				}
				m.Where = &conds
			}
			rule.Match = &m
		}
		if len(r.Except) > 0 {
			excepts := make([]gen.McpResourceScopeMatch, 0, len(r.Except))
			for _, e := range r.Except {
				excepts = append(excepts, gen.McpResourceScopeMatch{
					Paths: scopeList(e.Paths), FolderIds: scopeList(e.FolderIDs), ItemIds: scopeList(e.ItemIDs),
					PageIds: scopeList(e.PageIDs), Names: scopeList(e.Names), ChannelIds: scopeList(e.ChannelIDs),
				})
			}
			rule.Except = &excepts
		}
		rule.RemoveFields = scopeList(r.RemoveFields)
		out = append(out, rule)
	}
	return &out, diags
}

// ---- wire to state ----

func scopeListValue(in *[]string) types.List {
	if in == nil || len(*in) == 0 {
		return types.ListNull(types.StringType)
	}
	return stringSliceToList(in)
}

func scopeJSONValue(v any) types.String {
	if v == nil {
		return types.StringNull()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return types.StringNull()
	}
	return types.StringValue(string(b))
}

// resourceScopesFromSDK maps the stored rules into the model (nil for none)
// and into stored_resource_scopes, the JSON of the stored form.
func resourceScopesFromSDK(in *[]gen.McpResourceScopeRule) ([]MCPPolicyScopeRuleModel, types.String) {
	if in == nil || len(*in) == 0 {
		return nil, types.StringValue("[]")
	}
	stored := types.StringValue("[]")
	if b, err := json.Marshal(canonicalScopeRules(*in)); err == nil {
		stored = types.StringValue(string(b))
	}
	out := make([]MCPPolicyScopeRuleModel, 0, len(*in))
	for _, r := range *in {
		m := MCPPolicyScopeRuleModel{
			Connector:    types.StringNull(),
			Type:         types.StringNull(),
			RemoveFields: scopeListValue(r.RemoveFields),
		}
		if r.Connector != nil {
			m.Connector = types.StringValue(string(*r.Connector))
		}
		if r.Type != nil {
			m.Type = types.StringValue(string(*r.Type))
		}
		actions := []attr.Value{}
		if r.Actions != nil {
			for _, a := range *r.Actions {
				actions = append(actions, types.StringValue(string(a)))
			}
		}
		m.Actions = types.SetValueMust(types.StringType, actions)
		if r.Match != nil {
			mm := &MCPPolicyScopeMatchModel{
				Paths: scopeListValue(r.Match.Paths), FolderIDs: scopeListValue(r.Match.FolderIds),
				ItemIDs: scopeListValue(r.Match.ItemIds), PageIDs: scopeListValue(r.Match.PageIds),
				Names: scopeListValue(r.Match.Names), ChannelIDs: scopeListValue(r.Match.ChannelIds),
				Objects: scopeListValue(r.Match.Objects), ChannelTypes: types.ListNull(types.StringType),
			}
			if r.Match.ChannelTypes != nil && len(*r.Match.ChannelTypes) > 0 {
				ct := make([]string, 0, len(*r.Match.ChannelTypes))
				for _, t := range *r.Match.ChannelTypes {
					ct = append(ct, string(t))
				}
				mm.ChannelTypes = stringSliceToList(&ct)
			}
			if r.Match.Where != nil {
				for _, c := range *r.Match.Where {
					w := MCPPolicyScopeWhereModel{Field: strPtrToTF(c.Field), Op: types.StringNull(),
						Value: scopeJSONValue(c.Value), Values: types.StringNull()}
					if c.Op != nil {
						w.Op = types.StringValue(string(*c.Op))
					}
					if c.Values != nil {
						w.Values = scopeJSONValue(*c.Values)
					}
					mm.Where = append(mm.Where, w)
				}
			}
			m.Match = mm
		}
		if r.Except != nil {
			for _, e := range *r.Except {
				m.Except = append(m.Except, MCPPolicyScopeExceptModel{
					Paths: scopeListValue(e.Paths), FolderIDs: scopeListValue(e.FolderIds),
					ItemIDs: scopeListValue(e.ItemIds), PageIDs: scopeListValue(e.PageIds),
					Names: scopeListValue(e.Names), ChannelIDs: scopeListValue(e.ChannelIds),
				})
			}
		}
		out = append(out, m)
	}
	return out, stored
}

// canonicalScopeRules is the stored rules with each rule's actions sorted. The
// platform holds actions as a set; its order is deterministic today (an EnumSet),
// and sorting here keeps stored_resource_scopes stable whatever it becomes.
func canonicalScopeRules(in []gen.McpResourceScopeRule) []gen.McpResourceScopeRule {
	out := make([]gen.McpResourceScopeRule, len(in))
	for i, r := range in {
		if r.Actions != nil {
			a := append([]gen.McpResourceScopeRuleActions(nil), *r.Actions...)
			sort.Slice(a, func(x, y int) bool { return a[x] < a[y] })
			r.Actions = &a
		}
		out[i] = r
	}
	return out
}

// reconcileResourceScopes decides what resource_scopes holds after a refresh,
// as reconcileTargets does: the configured spelling while the stored form is
// unchanged since the last apply, the stored form once someone edited the
// policy elsewhere, and the stored form on import.
func reconcileResourceScopes(prior, refreshed MCPPolicyResourceModel) []MCPPolicyScopeRuleModel {
	if prior.StoredResourceScopes.IsNull() || prior.StoredResourceScopes.IsUnknown() {
		return refreshed.ResourceScopes
	}
	if refreshed.StoredResourceScopes.Equal(prior.StoredResourceScopes) {
		return prior.ResourceScopes
	}
	return refreshed.ResourceScopes
}

// ---- plan-time checks ----

// listElems returns a list's elements, or nil when it is null or unknown.
func listElems(v attr.Value) []attr.Value {
	l, ok := v.(types.List)
	if !ok || l.IsNull() || l.IsUnknown() {
		return nil
	}
	return l.Elements()
}

// objAttrs returns an object's attributes, or nil when it is null or unknown.
func objAttrs(v attr.Value) map[string]attr.Value {
	o, ok := v.(types.Object)
	if !ok || o.IsNull() || o.IsUnknown() {
		return nil
	}
	return o.Attributes()
}

// validateResourceScopes mirrors McpPolicyWriteCheck.resourceScopesRefusal's
// checks that need no lookup: the platform still makes every one, and the
// connector-specific ones (keys, id formats, servers) are its alone. It walks the
// raw values, so an unknown anywhere (a module variable, a deferred data source)
// is skipped rather than failing the plan.
func validateResourceScopes(scopes types.List, effectType string, effectKnown bool,
	denyListsTools bool, targets, instances types.List, resp *resource.ValidateConfigResponse) {
	rules := listElems(scopes)
	if len(rules) == 0 {
		return
	}
	root := path.Root("resource_scopes")
	if !targets.IsUnknown() && len(targets.Elements()) > 0 {
		resp.Diagnostics.AddAttributeError(root, "A policy with resource_scopes cannot name device targets",
			"Only the cloud gateway enforces Data Access Controls (resource_scopes_targets). Put the targets in a "+
				"policy of their own.")
	}
	if !instances.IsUnknown() && len(instances.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(root, "A policy with resource_scopes must name provider_instances",
			"Data Access Controls narrow the servers the policy names (resource_scopes_no_server).")
	}
	deny := effectKnown && effectType == "deny"
	if deny && denyListsTools {
		resp.Diagnostics.AddAttributeError(root, "A deny with resource_scopes cannot also name tools",
			"A deny's rules refuse resources, not tools (resource_scopes_deny_tools). Write a separate deny "+
				"for the tools.")
	}
	for i, el := range rules {
		rule := objAttrs(el)
		if rule == nil {
			continue
		}
		at := root.AtListIndex(i)
		if deny && len(listElems(rule["except"])) > 0 {
			resp.Diagnostics.AddAttributeError(at.AtName("except"), "A deny's rules cannot carry except",
				"Narrow the deny's roots instead (resource_scopes_deny_except).")
		}
		if deny && len(listElems(rule["remove_fields"])) > 0 {
			resp.Diagnostics.AddAttributeError(at.AtName("remove_fields"), "A deny's rules cannot carry remove_fields",
				"A deny refuses records; put remove_fields on the allow that grants them "+
					"(resource_scopes_deny_remove_fields).")
		}
		match := objAttrs(rule["match"])
		for j, wel := range listElems(match["where"]) {
			w := objAttrs(wel)
			if w == nil {
				continue
			}
			op, _ := w["op"].(types.String)
			value, _ := w["value"].(types.String)
			values, _ := w["values"].(types.String)
			if op.IsUnknown() || op.IsNull() || value.IsUnknown() || values.IsUnknown() {
				continue
			}
			wat := at.AtName("match").AtName("where").AtListIndex(j)
			list := op.ValueString() == "in" || op.ValueString() == "not_in"
			hasValue := !value.IsNull() && value.ValueString() != ""
			hasValues := !values.IsNull() && values.ValueString() != ""
			if list && (!hasValues || hasValue) {
				resp.Diagnostics.AddAttributeError(wat, "in and not_in take values",
					"Set values (a JSON-encoded list) and not value.")
				continue
			}
			if !list && (!hasValue || hasValues) {
				resp.Diagnostics.AddAttributeError(wat, "equals and not_equals take value",
					"Set value (one JSON-encoded string, number or boolean) and not values.")
				continue
			}
			// The JSON is checked here too, so a bad value fails the plan, not the apply.
			if list {
				_, _, d := decodeScopeJSON(values, wat.AtName("values").String(), true)
				resp.Diagnostics.Append(d...)
			} else {
				_, _, d := decodeScopeJSON(value, wat.AtName("value").String(), false)
				resp.Diagnostics.Append(d...)
			}
		}
	}
}

// dataAccessControlsNotEnabledCode is the platform's refusal of a policy write
// that adds or changes resource_scopes in a tenant without the
// data_access_controls feature (ferentin-platform#3559, 02d281418). The feature
// gates authoring only: stored rules stay enforced, and clearing them or
// leaving them as stored is accepted.
const dataAccessControlsNotEnabledCode = "data_access_controls_not_enabled"

// addMCPPolicyWriteError reports a failed policy create or update, explaining
// the Data Access Controls refusal and handing everything else to addSDKError.
func addMCPPolicyWriteError(diags *diag.Diagnostics, op string, err error) {
	var he *adminapi.HTTPError
	if errors.As(err, &he) && he.Status == http.StatusBadRequest &&
		strings.Contains(he.Body, dataAccessControlsNotEnabledCode) {
		diags.AddAttributeError(path.Root("resource_scopes"), op+" — Data Access Controls not enabled",
			"Adding or changing resource_scopes needs the tenant's Data Access Controls add-on (the tenant "+
				"feature data_access_controls), and this tenant does not have it. Ask Ferentin to turn it on.\n\n"+
				"Rules the policy already stores are still enforced. Removing resource_scopes from the "+
				"configuration clears them, which is accepted without the add-on.\n\nDetails: "+err.Error())
		return
	}
	addSDKError(diags, op, err)
}
