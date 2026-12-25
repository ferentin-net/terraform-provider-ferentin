package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// The 409 a MOVE to `enforce` gets is about fleet readiness, not a name clash,
// so it must not be reported with addSDKError's "already in use" text. A row
// already on `enforce` saves normally, so a 409 on it, like any request that
// does not send `enforce`, keeps the generic message.
func TestAddEndpointSettingsWriteError_EnforceConflict(t *testing.T) {
	conflict := fmt.Errorf("upsert: %w", adminapi.ErrConflict)
	sending := func(v string) adminapi.EndpointPolicySettingsWrite {
		h := gen.EndpointPolicySettingsRequestHookRuleEnforcement(v)
		return adminapi.EndpointPolicySettingsWrite{HookRuleEnforcement: &h}
	}

	for name, tc := range map[string]struct {
		sent      adminapi.EndpointPolicySettingsWrite
		prior     types.String
		wantFleet bool
	}{
		"create sending enforce":     {sending("enforce"), types.StringNull(), true},
		"shadow to enforce":          {sending("enforce"), types.StringValue("shadow"), true},
		"already enforcing":          {sending("enforce"), types.StringValue("enforce"), false},
		"sending shadow":             {sending("shadow"), types.StringValue("enforce"), false},
		"not sent (config omits it)": {adminapi.EndpointPolicySettingsWrite{}, types.StringValue("enforce"), false},
	} {
		var d diag.Diagnostics
		addEndpointSettingsWriteError(&d, "Failed to update endpoint policy settings", conflict, tc.sent,
			EndpointPolicySettingsResourceModel{HookRuleEnforcement: tc.prior})
		if len(d.Errors()) != 1 {
			t.Fatalf("%s: errors = %v, want exactly one", name, d.Errors())
		}
		summary := d.Errors()[0].Summary()
		if got := strings.Contains(summary, "fleet not ready"); got != tc.wantFleet {
			t.Errorf("%s: summary = %q, want fleet-readiness message = %v", name, summary, tc.wantFleet)
		}
		if tc.wantFleet && !strings.Contains(d.Errors()[0].Detail(), "hookRuleEnforcementCoverage") {
			t.Errorf("%s: detail does not point at hookRuleEnforcementCoverage", name)
		}
		if !tc.wantFleet && !strings.Contains(summary, "conflict with existing resource") {
			t.Errorf("%s: summary = %q, want addSDKError's generic conflict message", name, summary)
		}
	}
}

// credential_protection's 409 is the other way round: the platform refuses a
// move to report_only until the fleet reads it.
func TestAddEndpointSettingsWriteError_CredentialReportOnlyConflict(t *testing.T) {
	conflict := fmt.Errorf("upsert: %w", adminapi.ErrConflict)
	sending := func(v string) adminapi.EndpointPolicySettingsWrite {
		c := gen.EndpointPolicySettingsRequestCredentialProtection(v)
		return adminapi.EndpointPolicySettingsWrite{CredentialProtection: &c}
	}
	for name, tc := range map[string]struct {
		sent      adminapi.EndpointPolicySettingsWrite
		prior     types.String
		wantFleet bool
	}{
		"create sending report_only": {sending("report_only"), types.StringNull(), true},
		"enforce to report_only":     {sending("report_only"), types.StringValue("enforce"), true},
		"already report_only":        {sending("report_only"), types.StringValue("report_only"), false},
		"sending enforce":            {sending("enforce"), types.StringValue("report_only"), false},
		"not sent (config omits it)": {adminapi.EndpointPolicySettingsWrite{}, types.StringValue("enforce"), false},
	} {
		var d diag.Diagnostics
		addEndpointSettingsWriteError(&d, "Failed to update endpoint policy settings", conflict, tc.sent,
			EndpointPolicySettingsResourceModel{CredentialProtection: tc.prior})
		if len(d.Errors()) != 1 {
			t.Fatalf("%s: errors = %v, want exactly one", name, d.Errors())
		}
		summary := d.Errors()[0].Summary()
		if got := strings.Contains(summary, "credential_protection"); got != tc.wantFleet {
			t.Errorf("%s: summary = %q, want credential readiness message = %v", name, summary, tc.wantFleet)
		}
	}

	// Both moves in one apply name both.
	h := gen.EndpointPolicySettingsRequestHookRuleEnforcement("enforce")
	body := sending("report_only")
	body.HookRuleEnforcement = &h
	var d diag.Diagnostics
	addEndpointSettingsWriteError(&d, "op", conflict, body, EndpointPolicySettingsResourceModel{})
	if s := d.Errors()[0].Summary(); !strings.Contains(s, "hook_rule_enforcement") || !strings.Contains(s, "credential_protection") {
		t.Errorf("summary = %q, want both moves named", s)
	}
}

// browser_destination_recording's 409 (platform#3830) refuses turning it on
// until the fleet reads it. Turning it off is never refused.
func TestAddEndpointSettingsWriteError_BrowserRecordingConflict(t *testing.T) {
	conflict := fmt.Errorf("upsert: %w", adminapi.ErrConflict)
	sending := func(v string) adminapi.EndpointPolicySettingsWrite {
		b := gen.EndpointPolicySettingsRequestBrowserDestinationRecording(v)
		return adminapi.EndpointPolicySettingsWrite{BrowserDestinationRecording: &b}
	}
	for name, tc := range map[string]struct {
		sent      adminapi.EndpointPolicySettingsWrite
		prior     types.String
		wantFleet bool
	}{
		"create sending on":          {sending("on"), types.StringNull(), true},
		"off to on":                  {sending("on"), types.StringValue("off"), true},
		"already on":                 {sending("on"), types.StringValue("on"), false},
		"sending off":                {sending("off"), types.StringValue("on"), false},
		"not sent (config omits it)": {adminapi.EndpointPolicySettingsWrite{}, types.StringValue("off"), false},
	} {
		var d diag.Diagnostics
		addEndpointSettingsWriteError(&d, "Failed to update endpoint policy settings", conflict, tc.sent,
			EndpointPolicySettingsResourceModel{BrowserDestinationRecording: tc.prior})
		if len(d.Errors()) != 1 {
			t.Fatalf("%s: errors = %v, want exactly one", name, d.Errors())
		}
		summary := d.Errors()[0].Summary()
		if got := strings.Contains(summary, "browser_destination_recording"); got != tc.wantFleet {
			t.Errorf("%s: summary = %q, want recording readiness message = %v", name, summary, tc.wantFleet)
		}
	}

	// All three moves in one apply are named, and counted.
	h := gen.EndpointPolicySettingsRequestHookRuleEnforcement("enforce")
	c := gen.EndpointPolicySettingsRequestCredentialProtection("report_only")
	body := sending("on")
	body.HookRuleEnforcement, body.CredentialProtection = &h, &c
	var d diag.Diagnostics
	addEndpointSettingsWriteError(&d, "op", conflict, body, EndpointPolicySettingsResourceModel{})
	for _, attr := range []string{"hook_rule_enforcement", "credential_protection", "browser_destination_recording"} {
		if s := d.Errors()[0].Summary(); !strings.Contains(s, attr) {
			t.Errorf("summary = %q, want %s named", s, attr)
		}
	}
	if s := d.Errors()[0].Detail(); !strings.Contains(s, "3 such moves") {
		t.Errorf("detail = %q, want the three moves counted", s)
	}
}

// The value round-trips, is sent only when configured, and is one of the
// attributes a stale-version retry compares.
func TestEndpointSettings_BrowserRecording(t *testing.T) {
	on := gen.EndpointPolicySettingsResponseBrowserDestinationRecording("on")
	m := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{BrowserDestinationRecording: &on})
	if got := m.BrowserDestinationRecording.ValueString(); got != "on" {
		t.Errorf("read %q, want on", got)
	}
	// A platform older than the setting leaves it out.
	if old := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{}); !old.BrowserDestinationRecording.IsNull() {
		t.Errorf("read %v from a platform without the setting, want null", old.BrowserDestinationRecording)
	}

	body, _ := (&m).toWrite(context.Background())
	if body.BrowserDestinationRecording == nil || *body.BrowserDestinationRecording != "on" {
		t.Errorf("configured on: sent %v", body.BrowserDestinationRecording)
	}
	if sent := settingsSentFields(body); !slices.Contains(sent, "browser_destination_recording") {
		t.Errorf("sent fields = %v, want browser_destination_recording named", sent)
	}
	omitUnconfigured(&body, EndpointPolicySettingsResourceModel{BrowserDestinationRecording: types.StringNull()})
	if body.BrowserDestinationRecording != nil {
		t.Errorf("config omits it: sent %v, want nothing", *body.BrowserDestinationRecording)
	}
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		body, _ = (&EndpointPolicySettingsResourceModel{BrowserDestinationRecording: v}).toWrite(context.Background())
		if body.BrowserDestinationRecording != nil {
			t.Errorf("%v: sent %v, want nothing", v, *body.BrowserDestinationRecording)
		}
	}

	off := m
	off.BrowserDestinationRecording = types.StringValue("off")
	if got := settingsOwnedChanges(m, off, settingsOwnedAttrs); !slices.Equal(got, []string{"browser_destination_recording"}) {
		t.Errorf("changes = %v, want only browser_destination_recording", got)
	}
}

// mcp_server_destination_recording (endpoint#2228) round-trips, is sent only
// when configured, is one of the attributes a stale-version retry compares, and
// is never blamed for a fleet-readiness 409: the platform refuses neither move.
func TestEndpointSettings_McpServerRecording(t *testing.T) {
	off := gen.EndpointPolicySettingsResponseMcpServerDestinationRecording("off")
	m := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{McpServerDestinationRecording: &off})
	if got := m.McpServerDestinationRecording.ValueString(); got != "off" {
		t.Errorf("read %q, want off", got)
	}
	// A platform older than the setting leaves it out.
	if old := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{}); !old.McpServerDestinationRecording.IsNull() {
		t.Errorf("read %v from a platform without the setting, want null", old.McpServerDestinationRecording)
	}

	body, _ := (&m).toWrite(context.Background())
	if body.McpServerDestinationRecording == nil || *body.McpServerDestinationRecording != "off" {
		t.Errorf("configured off: sent %v", body.McpServerDestinationRecording)
	}
	if sent := settingsSentFields(body); !slices.Contains(sent, "mcp_server_destination_recording") {
		t.Errorf("sent fields = %v, want mcp_server_destination_recording named", sent)
	}
	var d diag.Diagnostics
	addEndpointSettingsWriteError(&d, "op", fmt.Errorf("upsert: %w", adminapi.ErrConflict), body,
		EndpointPolicySettingsResourceModel{McpServerDestinationRecording: types.StringValue("on")})
	if s := d.Errors()[0].Summary(); strings.Contains(s, "fleet not ready") {
		t.Errorf("summary = %q, want no fleet-readiness message", s)
	}
	omitUnconfigured(&body, EndpointPolicySettingsResourceModel{McpServerDestinationRecording: types.StringNull()})
	if body.McpServerDestinationRecording != nil {
		t.Errorf("config omits it: sent %v, want nothing", *body.McpServerDestinationRecording)
	}
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		body, _ = (&EndpointPolicySettingsResourceModel{McpServerDestinationRecording: v}).toWrite(context.Background())
		if body.McpServerDestinationRecording != nil {
			t.Errorf("%v: sent %v, want nothing", v, *body.McpServerDestinationRecording)
		}
	}

	on := m
	on.McpServerDestinationRecording = types.StringValue("on")
	if got := settingsOwnedChanges(m, on, settingsOwnedAttrs); !slices.Equal(got, []string{"mcp_server_destination_recording"}) {
		t.Errorf("changes = %v, want only mcp_server_destination_recording", got)
	}
}

// agent_flow_recording (platform#3840) round-trips, is sent only
// when configured, is one of the attributes a stale-version retry compares, and
// is never blamed for a fleet-readiness 409: the platform refuses neither move.
func TestEndpointSettings_AgentFlowRecording(t *testing.T) {
	off := gen.EndpointPolicySettingsResponseAgentFlowRecording("off")
	m := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{AgentFlowRecording: &off})
	if got := m.AgentFlowRecording.ValueString(); got != "off" {
		t.Errorf("read %q, want off", got)
	}
	// A platform older than the setting leaves it out.
	if old := endpointSettingsToModel(fixtureTenantID, &adminapi.EndpointPolicySettings{}); !old.AgentFlowRecording.IsNull() {
		t.Errorf("read %v from a platform without the setting, want null", old.AgentFlowRecording)
	}

	body, _ := (&m).toWrite(context.Background())
	if body.AgentFlowRecording == nil || *body.AgentFlowRecording != "off" {
		t.Errorf("configured off: sent %v", body.AgentFlowRecording)
	}
	if sent := settingsSentFields(body); !slices.Contains(sent, "agent_flow_recording") {
		t.Errorf("sent fields = %v, want agent_flow_recording named", sent)
	}
	var d diag.Diagnostics
	addEndpointSettingsWriteError(&d, "op", fmt.Errorf("upsert: %w", adminapi.ErrConflict), body,
		EndpointPolicySettingsResourceModel{AgentFlowRecording: types.StringValue("on")})
	if s := d.Errors()[0].Summary(); strings.Contains(s, "fleet not ready") {
		t.Errorf("summary = %q, want no fleet-readiness message", s)
	}
	omitUnconfigured(&body, EndpointPolicySettingsResourceModel{AgentFlowRecording: types.StringNull()})
	if body.AgentFlowRecording != nil {
		t.Errorf("config omits it: sent %v, want nothing", *body.AgentFlowRecording)
	}
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		body, _ = (&EndpointPolicySettingsResourceModel{AgentFlowRecording: v}).toWrite(context.Background())
		if body.AgentFlowRecording != nil {
			t.Errorf("%v: sent %v, want nothing", v, *body.AgentFlowRecording)
		}
	}

	on := m
	on.AgentFlowRecording = types.StringValue("on")
	if got := settingsOwnedChanges(m, on, settingsOwnedAttrs); !slices.Equal(got, []string{"agent_flow_recording"}) {
		t.Errorf("changes = %v, want only agent_flow_recording", got)
	}
}

// On Update, UseStateForUnknown puts the state value into the plan for an
// attribute the config leaves out, so the plan is known there. omitUnconfigured
// must still drop it, or every apply rewrites a value it does not manage.
func TestOmitUnconfigured_DropsStateCarriedValuesTheConfigDoesNotSet(t *testing.T) {
	plan := EndpointPolicySettingsResourceModel{
		HookRuleEnforcement:   types.StringValue("enforce"),
		UnapprovedAgentAction: types.StringValue("block"),
	}

	body, _ := plan.toWrite(context.Background())
	omitUnconfigured(&body, EndpointPolicySettingsResourceModel{
		HookRuleEnforcement:   types.StringNull(),
		UnapprovedAgentAction: types.StringNull(),
	})
	if body.HookRuleEnforcement != nil || body.UnapprovedAgentAction != nil {
		t.Errorf("config omits both: sent hook=%v agent=%v, want both omitted",
			body.HookRuleEnforcement, body.UnapprovedAgentAction)
	}

	body, _ = plan.toWrite(context.Background())
	omitUnconfigured(&body, plan)
	if body.HookRuleEnforcement == nil || *body.HookRuleEnforcement != "enforce" {
		t.Errorf("config sets hook_rule_enforcement: sent %v, want enforce", body.HookRuleEnforcement)
	}
	if body.UnapprovedAgentAction == nil {
		t.Error("config sets unapproved_agent_action: sent nothing, want it")
	}
}

// tool_vetting_risk_policy (ferentin_mcp_scope_defaults) is a plain object attribute (see the schema note), so
// the "all three tiers, each a known action" rule is a validator rather than
// Required + OneOf on nested attributes.
func TestLocalMcpRiskPolicyTiers(t *testing.T) {
	ctx := context.Background()
	obj := func(low, medium, high attr.Value) types.Object {
		return types.ObjectValueMust(localMcpRiskPolicyAttrTypes, map[string]attr.Value{
			"low": low, "medium": medium, "high": high,
		})
	}
	s := types.StringValue
	for name, tc := range map[string]struct {
		value   types.Object
		wantErr string
	}{
		"valid":          {obj(s("allow"), s("ask_once"), s("deny")), ""},
		"null policy":    {types.ObjectNull(localMcpRiskPolicyAttrTypes), ""},
		"unknown policy": {types.ObjectUnknown(localMcpRiskPolicyAttrTypes), ""},
		"unknown tier":   {obj(s("allow"), types.StringUnknown(), s("deny")), ""},
		"missing tier":   {obj(s("allow"), s("deny"), types.StringNull()), "high is required"},
		"bad action":     {obj(s("maybe"), s("deny"), s("deny")), "low must be one of"},
	} {
		resp := &validator.ObjectResponse{}
		localMcpRiskPolicyTiers{}.ValidateObject(ctx, validator.ObjectRequest{
			Path: path.Root("tool_vetting_risk_policy"), ConfigValue: tc.value,
		}, resp)
		if tc.wantErr == "" {
			if resp.Diagnostics.HasError() {
				t.Errorf("%s: unexpected error %v", name, resp.Diagnostics)
			}
			continue
		}
		if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), tc.wantErr) {
			t.Errorf("%s: diags = %v, want an error containing %q", name, resp.Diagnostics, tc.wantErr)
		}
	}
}
