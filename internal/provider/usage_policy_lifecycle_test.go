package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeUsagePolicies is an in-memory admin API for usage policies that applies
// the platform's write rules (TokenQuotaPolicyService): on update a present
// field replaces and an absent one is kept; an empty token_limits, cost_limits,
// criteria or edge_targets clears them; a unit_limits with no limit clears it;
// description "" is stored and echoed. A present alert_config replaces the
// stored one whole, so one sent without its channels loses them.
type fakeUsagePolicies struct {
	mu           sync.Mutex
	policy       map[string]any
	alertUpdates int // updates that carried an alert_config
	// Reads leave alert_config out and writes return it: the state a provider
	// from before the attribute left behind, applied with -refresh=false.
	hideAlertsOnRead bool
}

const fakeUsagePolicyID = "5f1c2a3b-4d5e-4f60-8a7b-9c0d1e2f3a4b"

func (f *fakeUsagePolicies) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := "/admin/tenants/" + fixtureTenantID + "/usage-policies"
	item := base + "/" + fakeUsagePolicyID
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodPost && r.URL.Path == base:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.policy = map[string]any{
			"id": fakeUsagePolicyID, "tenant_id": fixtureTenantID, "version": 0,
			"enabled": true, "action": "ENFORCE", "cost_traffic": "llm", "period_anchor_day": 1,
			"token_limits": map[string]any{}, "criteria": []any{},
		}
		for k, v := range body {
			f.apply(k, v)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.policy)
	case f.policy == nil && strings.HasPrefix(r.URL.Path, item):
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && r.URL.Path == item:
		out := maps.Clone(f.policy)
		if f.hideAlertsOnRead {
			delete(out, "alert_config")
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodPut && r.URL.Path == item:
		if want := fmt.Sprintf(`W/"%v"`, f.policy["version"]); r.Header.Get("If-Match") != want {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["alert_config"]; ok {
			f.alertUpdates++
		}
		for k, v := range body {
			f.apply(k, v)
		}
		f.policy["version"] = f.policy["version"].(int) + 1
		_ = json.NewEncoder(w).Encode(f.policy)
	case r.Method == http.MethodDelete && r.URL.Path == item:
		f.policy = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeUsagePolicies) apply(key string, v any) {
	obj, _ := v.(map[string]any)
	switch key {
	case "token_limits":
		f.policy[key] = obj // {} is the stored "no token limit"
	case "cost_limits", "edge_targets":
		if len(obj) == 0 {
			delete(f.policy, key)
		} else {
			f.policy[key] = obj
		}
	case "unit_limits":
		_, m := obj["units_per_minute"]
		_, d := obj["units_per_day"]
		_, mo := obj["units_per_month"]
		if !m && !d && !mo {
			delete(f.policy, key)
		} else {
			f.policy[key] = obj
		}
	default:
		f.policy[key] = v
	}
}

func usagePolicyLifecycleConfig(endpoint, body string) string {
	return fmt.Sprintf(`
provider "ferentin" {
  endpoint  = %q
  token     = "test-token"
  tenant_id = %q
}

resource "ferentin_usage_policy" "cap" {
%s
}
`, endpoint, fixtureTenantID, body)
}

// Create, then drop every optional block while adding another, then import:
// each step must leave nothing to plan. A field the update forgot to clear, or
// a response read back in a different form than the config wrote, fails here
// as "Provider produced inconsistent result" or a non-empty plan.
func TestUsagePolicy_Lifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeUsagePolicies{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	full := `
  name        = "cap"
  description = "developer tier"
  priority    = 10
  scope       = "USER"

  token_limits = {
    tokens_per_day = 1000000
  }
  unit_limits = {
    mcp_instance_id = "` + usageServerID + `"
    pool            = "credits"
    units_per_month = 123456789
  }
  criteria = [{
    operator = "AND"
    conditions = [{
      field    = "jwt.custom_claims.tier"
      operator = "equals"
      value    = jsonencode("developer")
    }]
  }]
  edge_targets = {
    public_edge = true
  }
`
	trimmed := `
  name              = "cap"
  priority          = 10
  scope             = "SHARED"
  action            = "MONITOR"
  cost_traffic      = "both"
  period_anchor_day = 15

  cost_limits = {
    cost_per_month = 12345678.91
  }
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: usagePolicyLifecycleConfig(srv.URL, full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "policy_id", fakeUsagePolicyID),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "unit_limits.units_per_month", "123456789"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "action", "ENFORCE"),
				),
			},
			{
				PreConfig: func() { fake.consoleSets("alert_config", consoleAlerts(80)) },
				Config:    usagePolicyLifecycleConfig(srv.URL, trimmed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "token_limits"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "unit_limits"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "edge_targets"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "description"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "criteria.#", "0"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "cost_limits.cost_per_month", "12345678.91"),
					func(_ *terraform.State) error { return fake.checkAlerts(0, true, consoleChannels(), 80) },
				),
			},
			{
				ResourceName:      "ferentin_usage_policy.cap",
				ImportState:       true,
				ImportStateId:     fixtureTenantID + "/" + fakeUsagePolicyID,
				ImportStateVerify: true,
			},
		},
	})
}

// The config owns enabled and thresholds once it sets them, the console owns the
// channels, and dropping the block hands everything back to the console.
func TestUsagePolicy_AlertConfigLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeUsagePolicies{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	const addr = "ferentin_usage_policy.cap"
	config := func(priority int, alerts string) string {
		return usagePolicyLifecycleConfig(srv.URL, fmt.Sprintf(`
  name         = "cap"
  priority     = %d
  scope        = "USER"
  token_limits = { tokens_per_day = 1000000 }
  %s
`, priority, alerts))
	}
	check := func(updates int, enabled bool, channels any, thresholds ...float64) resource.TestCheckFunc {
		return func(_ *terraform.State) error { return fake.checkAlerts(updates, enabled, channels, thresholds...) }
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(10, `alert_config = { enabled = true, thresholds = [100, 80] }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "alert_config.enabled", "true"),
					resource.TestCheckResourceAttr(addr, "alert_config.thresholds.#", "2"),
					check(0, true, nil, 80, 100),
				),
			},
			{ // The console adds channels, then the config changes a threshold.
				PreConfig: func() { fake.consoleSets("alert_config", consoleAlerts(80, 100)) },
				Config:    config(10, `alert_config = { enabled = true, thresholds = [50, 90] }`),
				Check:     check(1, true, consoleChannels(), 50, 90),
			},
			{ // An unrelated change does not write the alerts.
				Config: config(20, `alert_config = { enabled = true, thresholds = [50, 90] }`),
				Check:  check(1, true, consoleChannels(), 50, 90),
			},
			{ // A threshold changed in the console is put back.
				PreConfig: func() { fake.consoleSets("alert_config", consoleAlerts(70)) },
				Config:    config(20, `alert_config = { enabled = true, thresholds = [50, 90] }`),
				Check:     check(2, true, consoleChannels(), 50, 90),
			},
			{ // Dropping the block changes nothing.
				Config:   config(20, ""),
				PlanOnly: true,
			},
			{ // From here the console owns them, even beside another change.
				PreConfig: func() { fake.consoleSets("alert_config", consoleAlerts(70)) },
				Config:    config(30, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "alert_config.thresholds.#", "1"),
					check(2, true, consoleChannels(), 70),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     fixtureTenantID + "/" + fakeUsagePolicyID,
				ImportStateVerify: true,
			},
			{ // Off. The thresholds left out stay for when alerts are turned on again.
				Config: config(30, `alert_config = { enabled = false }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "alert_config.enabled", "false"),
					check(3, false, consoleChannels(), 70),
				),
			},
			{ // Another change beside a left-out thresholds does not lose them either.
				Config: config(40, `alert_config = { enabled = false }`),
				Check:  check(3, false, consoleChannels(), 70),
			},
		},
	})

	// Thresholds never set anywhere: the platform's defaults apply, stored as
	// none. The second step sends the alerts again, with nothing lost by it.
	fresh := &fakeUsagePolicies{}
	srv2 := httptest.NewServer(fresh)
	defer srv2.Close()
	fake, srv = fresh, srv2
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(10, `alert_config = { enabled = true }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "alert_config.thresholds.#"),
					check(0, true, nil),
				),
			},
			{
				Config: config(20, `alert_config = { enabled = true }`),
				Check:  check(1, true, nil),
			},
		},
	})

	// State that never recorded the console's alerts must not fail an apply.
	old := &fakeUsagePolicies{hideAlertsOnRead: true}
	srv3 := httptest.NewServer(old)
	defer srv3.Close()
	fake, srv = old, srv3
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config(10, "")},
			{
				PreConfig: func() { fake.consoleSets("alert_config", consoleAlerts(70)) },
				Config:    config(20, ""),
				Check:     check(0, true, consoleChannels(), 70),
			},
		},
	})
}

func consoleChannels() any {
	return []any{map[string]any{"type": "slack", "channel": "#ai-budget",
		"provider_instance_id": "3b0c1d2e-4f5a-4b6c-8d7e-9f0a1b2c3d4e"}}
}

func consoleAlerts(thresholds ...float64) map[string]any {
	pcts := make([]any, len(thresholds))
	for i, p := range thresholds {
		pcts[i] = p
	}
	return map[string]any{"enabled": true, "thresholds": pcts, "channels": consoleChannels()}
}

// consoleSets is someone saving the policy in the console between applies.
func (f *fakeUsagePolicies) consoleSets(key string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.policy[key] = v
	f.policy["version"] = f.policy["version"].(int) + 1
}

// checkAlerts compares the stored alert_config, and how many updates wrote it.
func (f *fakeUsagePolicies) checkAlerts(updates int, enabled bool, channels any, thresholds ...float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[string]any{"enabled": enabled}
	if len(thresholds) > 0 {
		want["thresholds"] = thresholds
	}
	if channels != nil {
		want["channels"] = channels
	}
	gotJSON, _ := json.Marshal(f.policy["alert_config"])
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		return fmt.Errorf("stored alert_config = %s, want %s", gotJSON, wantJSON)
	}
	if f.alertUpdates != updates {
		return fmt.Errorf("%d updates carried alert_config, want %d", f.alertUpdates, updates)
	}
	return nil
}
