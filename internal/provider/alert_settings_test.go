package provider

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	alertWorkspace = "3b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e"
	alertAddr      = "ferentin_alert_settings.this"
)

// fakeAlertSettings applies the platform's rules (AlertSettingsService): an
// absent part is kept, channels replaces the list, a source's channel must be on
// the list and goes when it leaves it, null sends a source back to the shared
// ones, and each part needs its own permission, all checked before any write.
type fakeAlertSettings struct {
	mu         sync.Mutex
	entitled   bool
	admin      bool
	canEdit    map[string]bool
	tell       bool
	channels   []map[string]any
	deliveries map[string]string
	bySource   map[string]map[string]any
	patches    []string
}

func newFakeAlertSettings() *fakeAlertSettings {
	return &fakeAlertSettings{
		entitled: true, admin: true, tell: true,
		canEdit:    map[string]bool{"llm": true, "spend": true},
		deliveries: map[string]string{"llm.usage_limit": "RIGHT_AWAY", "spend.spike": "RIGHT_AWAY", "spend.drift": "RIGHT_AWAY"},
		bySource:   map[string]map[string]any{},
	}
}

func (f *fakeAlertSettings) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/integrations/slack/installations") {
		_, _ = fmt.Fprintf(w, `[{"id":%q,"slackTeamId":"T1","slackTeamName":"Acme","slackTeamDomain":"acme","enabled":true}]`, alertWorkspace)
		return
	}
	if r.URL.Path != "/admin/tenants/"+fixtureTenantID+"/alert-settings" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPatch {
		raw, _ := io.ReadAll(r.Body)
		if status, message := f.patch(raw); status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"detail":%q}`, message)
			return
		}
		f.patches = append(f.patches, string(raw))
	}
	_ = json.NewEncoder(w).Encode(f.view())
}

func (f *fakeAlertSettings) patch(raw []byte) (int, string) {
	var body struct {
		Deliveries map[string]string         `json:"deliveries"`
		Sources    map[string]map[string]any `json:"source_channels"`
		Channels   *[]map[string]any         `json:"channels"`
		Tell       *bool                     `json:"tell_administrators"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return http.StatusBadRequest, err.Error()
	}
	if !f.admin && (body.Channels != nil || body.Tell != nil) {
		return http.StatusForbidden, "Only a tenant administrator can change the shared channels."
	}
	for key := range body.Deliveries {
		if _, ok := f.deliveries[key]; !ok {
			return http.StatusBadRequest, "Unknown alert."
		}
		if !f.canEdit[strings.SplitN(key, ".", 2)[0]] {
			return http.StatusForbidden, "You cannot change alerts for this source."
		}
	}
	for source := range body.Sources {
		if !f.canEdit[source] {
			return http.StatusForbidden, "You cannot change alerts for this source."
		}
	}
	if !f.entitled {
		return http.StatusForbidden, "Alerts is not included in your plan."
	}
	list := f.channels
	if body.Channels != nil {
		list = *body.Channels
	}
	listed := func(c map[string]any) bool {
		for _, l := range list {
			if l["type"] == "slack" && l["channel"] == c["channel"] && l["provider_instance_id"] == c["provider_instance_id"] {
				return true
			}
		}
		return false
	}
	bySource := map[string]map[string]any{}
	for source, c := range f.bySource {
		if listed(c) {
			bySource[source] = c
		}
	}
	for source, c := range body.Sources {
		switch {
		case c == nil:
			delete(bySource, source)
		case listed(c):
			bySource[source] = c
		default:
			return http.StatusBadRequest, "A source can only use a Slack channel that is on the shared list."
		}
	}
	f.channels, f.bySource = list, bySource
	for key, delivery := range body.Deliveries {
		f.deliveries[key] = delivery
	}
	if body.Tell != nil {
		f.tell = *body.Tell
	}
	return http.StatusOK, ""
}

func (f *fakeAlertSettings) view() map[string]any {
	var sources []map[string]any
	for _, source := range []string{"llm", "spend"} {
		var alerts []map[string]any
		for key, delivery := range f.deliveries {
			if strings.HasPrefix(key, source+".") {
				alerts = append(alerts, map[string]any{"key": key, "delivery": delivery, "fired_last_30_days": 2})
			}
		}
		s := map[string]any{"key": source, "available": true, "can_edit": f.entitled && f.canEdit[source], "alerts": alerts}
		if c, ok := f.bySource[source]; ok {
			s["slack_channel"] = c
		}
		sources = append(sources, s)
	}
	return map[string]any{"entitled": f.entitled, "can_manage_shared": f.entitled && f.admin, "preset": "custom",
		"tell_administrators": f.tell, "channels": f.channels, "sources": sources}
}

// lastPatch checks how many writes there were and what the last one sent.
func (f *fakeAlertSettings) lastPatch(count int, want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.patches) != count {
			return fmt.Errorf("%d writes, want %d: %v", len(f.patches), count, f.patches)
		}
		if got := f.patches[count-1]; got != want {
			return fmt.Errorf("last write = %s, want %s", got, want)
		}
		return nil
	}
}

func (f *fakeAlertSettings) set(change func()) func() {
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		change()
	}
}

func alertSettingsServer(t *testing.T, h http.Handler) func(body string) string {
	t.Helper()
	provider := hermeticProvider(t, h)
	return func(body string) string { return provider + body }
}

func alertSettingsBlock(body string) string {
	return "data \"ferentin_slack_workspace\" \"main\" {}\n" +
		"resource \"ferentin_alert_settings\" \"this\" {\n" + body + "\n}\n"
}

const (
	alertSlackAI  = `{ workspace_id = data.ferentin_slack_workspace.main.id, channel = "#ai" }`
	alertSlackFin = `{ workspace_id = data.ferentin_slack_workspace.main.id, channel = "#fin" }`
	wireSlackAI   = `{"channel":"#ai","provider_instance_id":"` + alertWorkspace + `","type":"slack"}`
	wireSlackFin  = `{"channel":"#fin","provider_instance_id":"` + alertWorkspace + `","type":"slack"}`
)

func TestAlertSettings_Lifecycle(t *testing.T) {
	fake := newFakeAlertSettings()
	config := alertSettingsServer(t, fake)
	full := `
  channels = {
    slack           = [` + alertSlackFin + `, ` + alertSlackAI + `]
    email_addresses = ["ops@acme.com", "cfo@acme.com"]
  }
  deliveries          = { "spend.spike" = "INBOX" }
  source_channels     = { spend = ` + alertSlackFin + ` }
  tell_administrators = false
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(alertSettingsBlock(full)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(alertAddr, "id", fixtureTenantID),
					resource.TestCheckResourceAttr(alertAddr, "channels.slack.#", "2"),
					resource.TestCheckResourceAttr(alertAddr, "deliveries.%", "1"),
					fake.lastPatch(1, `{"deliveries":{"spend.spike":"INBOX"},"source_channels":{"spend":`+wireSlackFin+`},`+
						`"channels":[`+wireSlackAI+`,`+wireSlackFin+`,{"addresses":["cfo@acme.com","ops@acme.com"],"type":"email"}],`+
						`"tell_administrators":false}`),
				),
			},
			{ // An alert the config does not name can change in the console without drift.
				PreConfig: fake.set(func() { fake.deliveries["spend.drift"] = "OFF" }),
				Config:    config(alertSettingsBlock(full)),
				PlanOnly:  true,
			},
			{ // One it names is put back, and nothing else is sent.
				PreConfig: fake.set(func() { fake.deliveries["spend.spike"] = "OFF" }),
				Config:    config(alertSettingsBlock(full)),
				Check:     fake.lastPatch(2, `{"deliveries":{"spend.spike":"INBOX"}}`),
			},
			{ // A dropped source goes back to the shared channels.
				Config: config(alertSettingsBlock(strings.Replace(full, "{ spend = "+alertSlackFin+" }", "{}", 1))),
				Check:  fake.lastPatch(3, `{"source_channels":{"spend":null}}`),
			},
			{
				ResourceName:            alertAddr,
				ImportState:             true,
				ImportStateId:           fixtureTenantID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"deliveries", "source_channels"}, // import reads every one
			},
			{
				ResourceName:  alertAddr,
				ImportState:   true,
				ImportStateId: "acme",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
			{ // Everything else dropped is left as it is, without a write.
				Config: config(alertSettingsBlock(`  deliveries = { "spend.spike" = "INBOX" }`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(alertAddr, "channels.slack.#"),
					resource.TestCheckNoResourceAttr(alertAddr, "tell_administrators"),
					fake.lastPatch(3, `{"source_channels":{"spend":null}}`),
					func(*terraform.State) error {
						if len(fake.channels) != 3 || fake.tell {
							return fmt.Errorf("dropped settings changed: %v tell=%v", fake.channels, fake.tell)
						}
						return nil
					},
				),
			},
			{ // An empty block clears the list.
				Config: config(alertSettingsBlock(`  channels = {}`)),
				Check:  fake.lastPatch(4, `{"channels":[]}`),
			},
			{ // An empty set means the same as none.
				Config: config(alertSettingsBlock(`  channels = { slack = [] }`)),
				Check:  fake.lastPatch(4, `{"channels":[]}`),
			},
		},
	})
}

// A 403 has three causes that need three different fixes, and the platform's
// status alone does not say which.
func TestAlertSettings_RefusalNamesTheCause(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*fakeAlertSettings)
		body  string
		want  string
	}{
		{"plan", func(f *fakeAlertSettings) { f.entitled = false }, `deliveries = { "spend.spike" = "OFF" }`, `not in the tenant's plan`},
		{"service client", func(f *fakeAlertSettings) { f.admin = false }, `tell_administrators = false`, `Only a tenant administrator`},
		{"source", func(f *fakeAlertSettings) { f.canEdit["spend"] = false },
			`deliveries = { "spend.spike" = "OFF", "llm.usage_limit" = "OFF" }`, "cannot change alerts from: `spend`"},
		{"unknown alert", func(*fakeAlertSettings) {}, `deliveries = { "spend.nope" = "OFF" }`, `Unknown alert`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeAlertSettings()
			tc.setup(fake)
			config := alertSettingsServer(t, fake)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      config(alertSettingsBlock(tc.body)),
					ExpectError: regexp.MustCompile(strings.ReplaceAll(regexp.QuoteMeta(tc.want), " ", `\s+`)),
				}},
			})
		})
	}
}

// A service client that manages deliveries never sends the parts it may not
// change, so CI can own them while an administrator owns the channels.
func TestAlertSettings_ServiceClientManagesDeliveries(t *testing.T) {
	fake := newFakeAlertSettings()
	fake.admin, fake.canEdit["spend"] = false, false
	config := alertSettingsServer(t, fake)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: config(alertSettingsBlock(`  deliveries = { "llm.usage_limit" = "INBOX" }`)),
			Check:  fake.lastPatch(1, `{"deliveries":{"llm.usage_limit":"INBOX"}}`),
		}},
	})
}

func TestAlertSettings_PlanErrors(t *testing.T) {
	many := make([]string, 17)
	for i := range many {
		many[i] = fmt.Sprintf(`{ workspace_id = %q, channel = "#c%d" }`, alertWorkspace, i)
	}
	slack := func(channel string) string {
		return fmt.Sprintf(`{ workspace_id = %q, channel = %q }`, alertWorkspace, channel)
	}
	config := alertSettingsServer(t, newFakeAlertSettings())
	for _, tc := range []struct{ name, body, want string }{
		{"nothing set", ``, `Missing Attribute Configuration`},
		{"too many channels", `channels = { slack = [` + strings.Join(many, ", ") + `] }`, `Too many channels`},
		{"sixteen and an address", `channels = { slack = [` + strings.Join(many[:16], ", ") + `], email_addresses = ["a@b.co"] }`, `Too many channels`},
		{"addresses that differ in case", `channels = { email_addresses = ["Ops@acme.com", "ops@acme.com"] }`, `Duplicate email address`},
		{"not an address", `channels = { email_addresses = ["ops"] }`, `must be an email address`},
		{"a source channel not listed", `channels = { slack = [` + slack("#ai") + `] }
  source_channels = { spend = ` + slack("ai") + ` }`, `Not on the shared list`},
		{"a delivery that does not exist", `deliveries = { "spend.spike" = "NOW" }`, `RIGHT_AWAY`},
		{"a team id for the workspace", `channels = { slack = [{ workspace_id = "T0123ABCD", channel = "#ai" }] }`, `ferentin_slack_workspace`},
		{"a channel with a space", `channels = { slack = [` + slack("#ai alerts") + `] }`, `Slack channel name or id`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      config("resource \"ferentin_alert_settings\" \"this\" {\n  " + tc.body + "\n}\n"),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(strings.ReplaceAll(regexp.QuoteMeta(tc.want), " ", `\s+`)),
				}},
			})
		})
	}
}

// Set order is not part of a set, so two orders are one list and no write.
func TestAlertSettingsChange_IgnoresSetOrder(t *testing.T) {
	ch := func(name string) AlertSlackChannelModel {
		return AlertSlackChannelModel{WorkspaceID: types.StringValue(alertWorkspace), Channel: types.StringValue(name)}
	}
	a := AlertSettingsResourceModel{Channels: &AlertChannelsModel{Slack: []AlertSlackChannelModel{ch("#a"), ch("#b")},
		EmailAddresses: []types.String{types.StringValue("x@y.z"), types.StringValue("a@y.z")}}}
	b := AlertSettingsResourceModel{Channels: &AlertChannelsModel{Slack: []AlertSlackChannelModel{ch("#b"), ch("#a")},
		EmailAddresses: []types.String{types.StringValue("a@y.z"), types.StringValue("x@y.z")}}}
	if got := alertSettingsChange(a, b); got.Channels != nil {
		t.Errorf("channels = %+v, want nothing to send", *got.Channels)
	}
}

func TestSlackWorkspaceDataSources(t *testing.T) {
	const two = `[{"id":"3b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e","slackTeamId":"T1","slackTeamName":"Acme","slackTeamDomain":"acme","enabled":true},
		{"id":"4b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e","slackTeamId":"T2","slackTeamName":"Acme","enabled":true,"installedAt":"2026-12-01T10:00:00Z"},
		{"id":"5b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e","slackTeamId":"T3","slackTeamName":"Aaa old","enabled":false}]`
	var mu sync.Mutex
	list := two
	config := alertSettingsServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(list))
	}))
	one := func(filter string) string { return config(`data "ferentin_slack_workspace" "w" { ` + filter + ` }`) }
	const addr, all = "data.ferentin_slack_workspace.w", "data.ferentin_slack_workspaces.all"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: one(`slack_team_id = "T2"`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "id", "4b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e"),
				resource.TestCheckResourceAttr(addr, "name", "Acme"),
				resource.TestCheckNoResourceAttr(addr, "domain"))},
			{Config: one(`domain = "acme"`), Check: resource.TestCheckResourceAttr(addr, "slack_team_id", "T1")},
			{Config: one(`name = "Acme"`), ExpectError: regexp.MustCompile(`(?s)More than one.*Acme \(T1\), Acme\s+\(T2\)`)},
			{Config: one(``), ExpectError: regexp.MustCompile(`More than one`)},
			{Config: one(`slack_team_id = "T3"`), ExpectError: regexp.MustCompile(`No connected Slack workspace matches`)},
			{Config: config(`data "ferentin_slack_workspaces" "all" {}`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(all, "workspaces.#", "3"),
				resource.TestCheckResourceAttr(all, "workspaces.0.name", "Aaa old"),
				resource.TestCheckResourceAttr(all, "workspaces.0.connected", "false"),
				resource.TestCheckResourceAttr(all, "workspaces.2.connected_at", "2026-12-01T10:00:00Z"))},
			{
				PreConfig:   func() { mu.Lock(); defer mu.Unlock(); list = `[]` },
				Config:      one(``),
				ExpectError: regexp.MustCompile(`No Slack workspace is connected`),
			},
		},
	})
}
