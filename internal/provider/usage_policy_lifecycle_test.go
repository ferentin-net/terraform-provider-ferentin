package provider

import (
	"encoding/json"
	"fmt"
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
// description "" is stored and echoed. alert_config set outside Terraform must
// survive every apply.
type fakeUsagePolicies struct {
	mu     sync.Mutex
	policy map[string]any
}

const fakeUsagePolicyID = "5f1c2a3b-4d5e-4f60-8a7b-9c0d1e2f3a4b"

func (f *fakeUsagePolicies) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := "/admin/tenants/" + fixtureTenantID + "/token-quota-policies"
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
			// Set in the console; Terraform does not manage it.
			"alert_config": map[string]any{"enabled": true, "thresholds": []any{80.0}},
		}
		for k, v := range body {
			f.apply(k, v)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.policy)
	case f.policy == nil && strings.HasPrefix(r.URL.Path, item):
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && r.URL.Path == item:
		_ = json.NewEncoder(w).Encode(f.policy)
	case r.Method == http.MethodPut && r.URL.Path == item:
		if want := fmt.Sprintf(`W/"%v"`, f.policy["version"]); r.Header.Get("If-Match") != want {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["alert_config"]; ok {
			w.WriteHeader(http.StatusTeapot) // the provider must never send it
			return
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
  scope       = "MCP_INSTANCE"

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
				Config: usagePolicyLifecycleConfig(srv.URL, trimmed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "token_limits"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "unit_limits"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "edge_targets"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.cap", "description"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "criteria.#", "0"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.cap", "cost_limits.cost_per_month", "12345678.91"),
					func(_ *terraform.State) error { return fake.alertKept() },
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

func (f *fakeUsagePolicies) alertKept() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.policy == nil || f.policy["alert_config"] == nil {
		return fmt.Errorf("alert_config set outside Terraform was lost: %v", f.policy)
	}
	return nil
}
