package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccUsagePolicy_basic runs ferentin_usage_policy against a real
// platform: create with every optional block the fake API in
// TestUsagePolicy_Lifecycle also covers, then an apply that drops them while
// changing scope, action and the reset day, then an import. The platform's own
// defaults (criteria `value_type` and `case_sensitive`, an empty description
// stored as "") and shape checks are what this adds over the unit test.
//
// Needs `policy:rw` and the `token_quota_policy` feature on the tenant. Clearing
// token limits and criteria needs ferentin-platform 7e0d4a1aa and 6aa4eb85a.
func TestAccUsagePolicy_basic(t *testing.T) {
	name := "tf-acc-usage-" + randomSuffix(t)
	full := fmt.Sprintf(`
  name        = %q
  description = "acceptance test"
  priority    = 900
  scope       = "USER"

  token_limits = {
    tokens_per_day   = 1000000
    tokens_per_month = 20000000
  }
  cost_limits = {
    cost_per_day = 25.5
  }
  cost_traffic = "both"
  alert_config = {
    enabled    = true
    thresholds = [100, 75]
  }

  criteria = [{
    operator = "AND"
    conditions = [{
      field    = "jwt.custom_claims.tier"
      operator = "equals"
      value    = jsonencode("tf-acc")
    }]
  }]
  edge_targets = {
    public_edge = true
  }
`, name)
	trimmed := fmt.Sprintf(`
  name              = %q
  priority          = 901
  scope             = "SHARED"
  action            = "MONITOR"
  period_anchor_day = 15

  cost_limits = {
    cost_per_month = 12345678.91
  }
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configUsagePolicy(full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("ferentin_usage_policy.test", "policy_id"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "token_limits.tokens_per_month", "20000000"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "cost_limits.cost_per_day", "25.5"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "criteria.#", "1"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "criteria.0.conditions.0.value_type", "string"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "action", "ENFORCE"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "alert_config.enabled", "true"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "alert_config.thresholds.#", "2"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "managed_by", "iac"),
				),
			},
			{
				Config: configUsagePolicy(trimmed),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.test", "token_limits"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.test", "edge_targets"),
					resource.TestCheckNoResourceAttr("ferentin_usage_policy.test", "description"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "criteria.#", "0"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "cost_traffic", "llm"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "period_anchor_day", "15"),
					// Dropped from the config, so kept as it was.
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "alert_config.thresholds.#", "2"),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "cost_limits.cost_per_month", "12345678.91"),
				),
			},
			{
				ResourceName:      "ferentin_usage_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccUsagePolicy_unitLimits caps one MCP server connection's metered
// units, then removes the cap. It needs a connection whose card declares a
// metering pool, which a tenant does not have by default, so it runs only when
// FERENTIN_ACC_METERED_SERVER_ID (the connection's UUID) and
// FERENTIN_ACC_METERED_POOL (a pool id from its card) are set.
func TestAccUsagePolicy_unitLimits(t *testing.T) {
	serverID, pool := os.Getenv("FERENTIN_ACC_METERED_SERVER_ID"), os.Getenv("FERENTIN_ACC_METERED_POOL")
	if os.Getenv("TF_ACC") != "" && (serverID == "" || pool == "") {
		t.Skip("set FERENTIN_ACC_METERED_SERVER_ID and FERENTIN_ACC_METERED_POOL to run")
	}
	name := "tf-acc-units-" + randomSuffix(t)
	withUnits := fmt.Sprintf(`
  name         = %q
  priority     = 902
  scope        = "MCP_INSTANCE"
  cost_traffic = "mcp"

  unit_limits = {
    mcp_instance_id = %q
    pool            = %q
    units_per_day   = 500
  }
`, name, serverID, pool)
	withoutUnits := fmt.Sprintf(`
  name         = %q
  priority     = 902
  scope        = "MCP_INSTANCE"
  cost_traffic = "mcp"

  cost_limits = {
    cost_per_day = 5
  }
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: configUsagePolicy(withUnits),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "unit_limits.pool", pool),
					resource.TestCheckResourceAttr("ferentin_usage_policy.test", "unit_limits.units_per_day", "500"),
				),
			},
			{
				Config: configUsagePolicy(withoutUnits),
				Check:  resource.TestCheckNoResourceAttr("ferentin_usage_policy.test", "unit_limits"),
			},
		},
	})
}

func configUsagePolicy(body string) string {
	return fmt.Sprintf(`
resource "ferentin_usage_policy" "test" {
%s
}
`, body)
}
