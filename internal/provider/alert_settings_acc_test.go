package provider

import (
	"context"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// TestAccAlertSettings_deliveries changes one alert on a real platform. It
// touches only a delivery, which a service client may
// change, and restores the tenant's own value afterwards: the settings are one
// per tenant and have no delete.
//
// Needs `policy:rw` and a tenant on the Business plan or above.
func TestAccAlertSettings_deliveries(t *testing.T) {
	const alert, addr = "llm.usage_limit", "ferentin_alert_settings.test"
	config := func(delivery string) string {
		return `resource "ferentin_alert_settings" "test" { deliveries = { "` + alert + `" = "` + delivery + `" } }`
	}
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			ctx, sdk, tenant := context.Background(), testAccSDK(t), os.Getenv(envTenantID)
			got, err := sdk.AlertSettings().Get(ctx, tenant)
			if err != nil {
				t.Fatalf("read alert settings: %v", err)
			}
			if got.Entitled == nil || !*got.Entitled {
				t.Skip("the tenant's plan does not include Alerts")
			}
			before, _ := alertSettingsByKey(got)
			t.Cleanup(func() {
				restore := adminapi.AlertSettingsUpdate{Deliveries: map[string]string{alert: before[alert]}}
				if _, err := sdk.AlertSettings().Update(ctx, tenant, restore); err != nil {
					t.Errorf("restore %s to %s: %v", alert, before[alert], err)
				}
			})
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             func(*terraform.State) error { return nil }, // destroy leaves them in force
		Steps: []resource.TestStep{
			{Config: config("INBOX"), Check: resource.TestCheckResourceAttr(addr, "deliveries."+alert, "INBOX")},
			{Config: config("RIGHT_AWAY"), Check: resource.TestCheckResourceAttr(addr, "deliveries."+alert, "RIGHT_AWAY")},
		},
	})
}
