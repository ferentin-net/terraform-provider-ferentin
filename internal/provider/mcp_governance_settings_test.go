package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi/gen"
)

// Both postures are required on the wire, so one the config leaves out is sent
// as current holds it; the version pin is sent only when configured.
func TestGovernanceToWrite(t *testing.T) {
	current := MCPGovernanceSettingsResourceModel{
		AccessFailPosture: types.StringValue("open"), ContentFailPosture: types.StringValue("closed"),
		Version: types.Int64Value(3),
	}
	plan := MCPGovernanceSettingsResourceModel{
		AccessFailPosture: types.StringUnknown(), ContentFailPosture: types.StringValue("open"),
		LocalRequireVersionPin: types.BoolUnknown(),
	}
	config := MCPGovernanceSettingsResourceModel{
		AccessFailPosture: types.StringNull(), ContentFailPosture: types.StringValue("open"),
		LocalRequireVersionPin: types.BoolNull(),
	}
	body := governanceToWrite(plan, config, current)
	if body.AccessFailPosture != "open" || body.ContentFailPosture != "open" {
		t.Errorf("postures = %s / %s, want open (kept) / open (configured)", body.AccessFailPosture, body.ContentFailPosture)
	}
	if body.ExpectedVersion == nil || *body.ExpectedVersion != 3 {
		t.Errorf("expectedVersion = %v, want 3", body.ExpectedVersion)
	}
	if body.LocalRequireVersionPin != nil {
		t.Errorf("version pin sent without config: %v", *body.LocalRequireVersionPin)
	}

	plan.LocalRequireVersionPin, config.LocalRequireVersionPin = types.BoolValue(false), types.BoolValue(false)
	if body = governanceToWrite(plan, config, current); body.LocalRequireVersionPin == nil || *body.LocalRequireVersionPin {
		t.Errorf("configured false not sent: %v", body.LocalRequireVersionPin)
	}

	// Nothing to keep (a platform answer without a posture): closed, the
	// platform's default, never an empty value the PUT would refuse.
	body = governanceToWrite(plan, config, MCPGovernanceSettingsResourceModel{})
	if body.AccessFailPosture != "closed" || body.ExpectedVersion != nil {
		t.Errorf("empty current: access = %q, version = %v", body.AccessFailPosture, body.ExpectedVersion)
	}
}

func TestGovernanceToModel(t *testing.T) {
	closed := gen.TenantMcpGovernanceSettingsResponseAccessFailPosture("closed")
	v := int32(0)
	m := governanceToModel(fixtureTenantID, &adminapi.MCPGovernanceSettings{AccessFailPosture: &closed, Version: &v})
	if m.ID.ValueString() != fixtureTenantID || m.AccessFailPosture.ValueString() != "closed" ||
		m.Version.ValueInt64() != 0 || m.LocalRequireVersionPin.ValueBool() || m.LocalRequireVersionPin.IsNull() {
		t.Errorf("model = %+v", m)
	}
}

func TestAddGovernanceWriteError(t *testing.T) {
	open := func() adminapi.MCPGovernanceSettingsWrite {
		return adminapi.MCPGovernanceSettingsWrite{ContentFailPosture: "open"}
	}
	alreadyOpen := gen.TenantMcpGovernanceSettingsResponseContentFailPosture("open")
	for name, tc := range map[string]struct {
		err     error
		body    adminapi.MCPGovernanceSettingsWrite
		current *adminapi.MCPGovernanceSettings
		want    string
	}{
		"concurrent edit":      {fmt.Errorf("put: %w", adminapi.ErrConflict), open(), nil, "changed by someone else"},
		"opening content":      {fmt.Errorf("put: %w", adminapi.ErrForbidden), open(), nil, "needs policy:rw"},
		"content already open": {fmt.Errorf("put: %w", adminapi.ErrForbidden), open(), &adminapi.MCPGovernanceSettings{ContentFailPosture: &alreadyOpen}, "insufficient permissions"},
		"closing, 403 anyway":  {fmt.Errorf("put: %w", adminapi.ErrForbidden), adminapi.MCPGovernanceSettingsWrite{ContentFailPosture: "closed"}, nil, "insufficient permissions"},
	} {
		var d diag.Diagnostics
		addGovernanceWriteError(&d, "op", tc.err, tc.body, tc.current)
		if len(d.Errors()) != 1 || !strings.Contains(d.Errors()[0].Summary(), tc.want) {
			t.Errorf("%s: diags = %v, want a summary containing %q", name, d, tc.want)
		}
	}
}
