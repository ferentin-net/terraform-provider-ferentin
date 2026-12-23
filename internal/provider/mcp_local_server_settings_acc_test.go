package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccMCPLocalServerSettings limits a server no device runs (its program
// path is random), so nothing on a managed device changes.
func TestAccMCPLocalServerSettings(t *testing.T) {
	name := "tf-acc-" + randomSuffix(t)
	cfg := func(settings string) string {
		return providerBlock() + fmt.Sprintf(`
resource "ferentin_mcp_local_server" "test" {
  display_name  = %[1]q
  argv_template = ["/opt/%[1]s/bin/server", "--stdio"]
}
`, name) + settings
	}
	both := func(mode, hosts, read string) string {
		return cfg(fmt.Sprintf(`
resource "ferentin_mcp_local_server_network" "test" {
  server_id = ferentin_mcp_local_server.test.server_id
  mode      = %[1]q
  hosts     = %[2]s
}

resource "ferentin_mcp_local_server_containment" "test" {
  server_id = ferentin_mcp_local_server.test.server_id
  mode      = %[1]q
  read      = %[3]s
}
`, mode, hosts, read))
	}
	network, containment := "ferentin_mcp_local_server_network.test", "ferentin_mcp_local_server_containment.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: both("report", `["API.example.com.", "*.example.net"]`, `["/opt/acme/share", "~/Documents/Reports"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(network, "stored_hosts.*", "api.example.com"),
					resource.TestCheckResourceAttr(containment, "read.#", "2")),
			},
			{ResourceName: containment, ImportState: true, ImportStateVerify: true},
			{Config: both("enforce", `[]`, `[]`), Check: resource.TestCheckResourceAttr(network, "hosts.#", "0")},
			{ // Destroying a setting goes back to inheriting, and it can be made again.
				Config: cfg(""),
			},
			{Config: both("enforce", `["api.example.com"]`, `["/opt/acme/share"]`),
				Check: resource.TestCheckResourceAttr(network, "mode", "enforce")},
		},
	})
}
