package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccMCPScopeDefaults_shimPostures covers the two MCP shim postures and
// credential_protection on a fresh device group, so neither the tenant default
// nor any device is touched. The group has no devices, so the fleet gates have
// nothing to wait for. Each step relies on the framework's post-apply
// empty-plan check, which is what proves the planned modes match the
// platform's:
//
//  1. Both postures off with no mode: planned and stored report_only.
//  2. The mode left out again, and credential_protection moved to
//     report_only: an unset mode stays as stored.
//  3. Refresh: step 2 wrote only the settings, which moved the shared row's
//     version under the scope defaults' state (see
//     TestAccMCPScopeDefaults_deviceGroup).
//  4. Import, with the write-only acknowledgement ignored.
func TestAccMCPScopeDefaults_shimPostures(t *testing.T) {
	suffix := randomSuffix(t)
	const r = "ferentin_mcp_scope_defaults.group"
	const s = "ferentin_endpoint_policy_settings.group"
	cfg := func(credential, shims string) string {
		return fmt.Sprintf(`
resource "ferentin_device_group" "test" {
  name   = "tf-acc-dg-shim-%[1]s"
  source = "manual"
}

resource "ferentin_endpoint_policy_settings" "group" {
  device_group_id       = ferentin_device_group.test.group_id
  credential_protection = %[2]q
}

resource "ferentin_mcp_scope_defaults" "group" {
  device_group_id = ferentin_device_group.test.group_id
%[3]s
  depends_on = [ferentin_endpoint_policy_settings.group]
}
`, suffix, credential, shims)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("enforce", `
  local_mcp_via_shim  = "off"
  remote_mcp_via_shim = "off"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(s, "credential_protection", "enforce"),
					resource.TestCheckResourceAttr(r, "local_mcp_via_shim", "off"),
					resource.TestCheckResourceAttr(r, "local_mcp_via_shim_mode", "report_only"),
					resource.TestCheckNoResourceAttr(r, "local_mcp_via_shim_effective_mode"),
					resource.TestCheckResourceAttr(r, "remote_mcp_via_shim", "off"),
					resource.TestCheckResourceAttr(r, "remote_mcp_via_shim_mode", "report_only"),
					resource.TestCheckNoResourceAttr(r, "remote_mcp_via_shim_effective_mode"),
					resource.TestCheckResourceAttr(r, "source", "device_group"),
				),
			},
			{
				Config: cfg("report_only", `
  local_mcp_via_shim       = "off"
  remote_mcp_via_shim      = "off"
  remote_mcp_via_shim_mode = "report_only"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(s, "credential_protection", "report_only"),
					resource.TestCheckResourceAttr(r, "remote_mcp_via_shim_mode", "report_only"),
				),
			},
			{RefreshState: true},
			{
				ResourceName:            r,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"local_mcp_via_shim_acknowledge_readiness"},
			},
		},
	})
}

// TestAccEndpointPolicySettings_browserRecording turns browser site recording
// on and off again on a fresh device group. The group has no devices, so the
// fleet gate has nothing to wait for. The middle step leaves it out of the
// config: the stored value stays, and the post-apply plan is empty.
func TestAccEndpointPolicySettings_browserRecording(t *testing.T) {
	suffix := randomSuffix(t)
	const s = "ferentin_endpoint_policy_settings.group"
	cfg := func(fields string) string {
		return fmt.Sprintf(`
resource "ferentin_device_group" "test" {
  name   = "tf-acc-dg-browser-%[1]s"
  source = "manual"
}

resource "ferentin_endpoint_policy_settings" "group" {
  device_group_id = ferentin_device_group.test.group_id
%[2]s
}
`, suffix, fields)
	}
	check := func(want string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr(s, "browser_destination_recording", want)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`  browser_destination_recording = "on"`), Check: check("on")},
			{Config: cfg(`  ech_strip_enabled = true`), Check: check("on")},
			{Config: cfg(`  browser_destination_recording = "off"`), Check: check("off")},
			{ResourceName: s, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccEndpointPolicySettings_mcpServerRecording turns destination recording
// off and on again on a fresh device group. The middle step leaves it out of the
// config: the stored value stays, and the post-apply plan is empty.
func TestAccEndpointPolicySettings_mcpServerRecording(t *testing.T) {
	suffix := randomSuffix(t)
	const s = "ferentin_endpoint_policy_settings.group"
	cfg := func(fields string) string {
		return fmt.Sprintf(`
resource "ferentin_device_group" "test" {
  name   = "tf-acc-dg-destinations-%[1]s"
  source = "manual"
}

resource "ferentin_endpoint_policy_settings" "group" {
  device_group_id = ferentin_device_group.test.group_id
%[2]s
}
`, suffix, fields)
	}
	check := func(want string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr(s, "mcp_server_destination_recording", want)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`  mcp_server_destination_recording = "off"`), Check: check("off")},
			{Config: cfg(`  ech_strip_enabled = true`), Check: check("off")},
			{Config: cfg(`  mcp_server_destination_recording = "on"`), Check: check("on")},
			{ResourceName: s, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccEndpointPolicySettings_agentFlowRecording turns agent connection recording
// off and on again on a fresh device group. The middle step leaves it out of the
// config: the stored value stays, and the post-apply plan is empty.
func TestAccEndpointPolicySettings_agentFlowRecording(t *testing.T) {
	suffix := randomSuffix(t)
	const s = "ferentin_endpoint_policy_settings.group"
	cfg := func(fields string) string {
		return fmt.Sprintf(`
resource "ferentin_device_group" "test" {
  name   = "tf-acc-dg-agent-flows-%[1]s"
  source = "manual"
}

resource "ferentin_endpoint_policy_settings" "group" {
  device_group_id = ferentin_device_group.test.group_id
%[2]s
}
`, suffix, fields)
	}
	check := func(want string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttr(s, "agent_flow_recording", want)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`  agent_flow_recording = "off"`), Check: check("off")},
			{Config: cfg(`  ech_strip_enabled = true`), Check: check("off")},
			{Config: cfg(`  agent_flow_recording = "on"`), Check: check("on")},
			{ResourceName: s, ImportState: true, ImportStateVerify: true},
		},
	})
}

// TestAccMCPScopeDefaults_localShimEnforceFirst: enforce on a scope that is
// not on is refused (report_only first), whatever the deployment's switches
// say, so this needs nothing switched on.
func TestAccMCPScopeDefaults_localShimEnforceFirst(t *testing.T) {
	suffix := randomSuffix(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "ferentin_device_group" "test" {
  name   = "tf-acc-dg-shim-enf-%s"
  source = "manual"
}

resource "ferentin_mcp_scope_defaults" "group" {
  device_group_id         = ferentin_device_group.test.group_id
  local_mcp_via_shim      = "on"
  local_mcp_via_shim_mode = "enforce"
}
`, suffix),
				ExpectError: regexp.MustCompile(`report_only\s+first`),
			},
		},
	})
}

// TestAccAIAgent_mcpClientLocality sets the locality override, changes it,
// and imports it, on an agent of its own. Setting it needs clients:rw, which
// the acceptance client may not hold: without FERENTIN_ACC_CLIENTS_RW=1 the
// test asserts the refusal names that scope instead.
func TestAccAIAgent_mcpClientLocality(t *testing.T) {
	name := "tf-acc-agent-loc-" + randomSuffix(t)
	if os.Getenv("FERENTIN_ACC_CLIENTS_RW") != "1" {
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { testAccPreCheck(t) },
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{{
				Config:      localityAgentConfig(name, "device"),
				ExpectError: regexp.MustCompile(`needs clients:rw`),
			}},
		})
		return
	}
	const r = "ferentin_ai_agent.test"
	cfg := func(locality string) string { return localityAgentConfig(name, locality) }
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("device"),
				Check:  resource.TestCheckResourceAttr(r, "mcp_client_locality", "device"),
			},
			{
				Config: cfg("cloud"),
				Check:  resource.TestCheckResourceAttr(r, "mcp_client_locality", "cloud"),
			},
			{
				ResourceName:            r,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret"},
			},
		},
	})
}

func localityAgentConfig(name, locality string) string {
	return providerBlock() + fmt.Sprintf(`
resource "ferentin_ai_agent" "test" {
  name                       = %q
  agent_platform             = "claude"
  application_type           = "SERVICE"
  token_endpoint_auth_method = "client_secret_basic"
  scopes                     = ["llm", "mcp"]
  grant_types                = ["client_credentials"]
  mcp_client_locality        = %q
}
`, name, locality)
}
