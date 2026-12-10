package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const fakeWifServerID = "7e2a1b3c-4d5e-4f6a-8b7c-9d0e1f2a3b4c"

// fakeWifServers is an in-memory admin API for one MCP server that applies the
// platform's update rules for google_wif (McpProviderInstanceService): PUT
// keeps an absent field, moving off google_wif clears the identity and the
// pause, and the callers are read at create and never returned.
type fakeWifServers struct {
	mu       sync.Mutex
	server   map[string]any
	lastPost map[string]any
	lastPut  map[string]any
}

func (f *fakeWifServers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := "/admin/tenants/" + fixtureTenantID + "/mcp-servers"
	item := base + "/" + fakeWifServerID
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodPost && r.URL.Path == base:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.lastPost = body
		f.server = map[string]any{"id": fakeWifServerID, "tenant_id": fixtureTenantID, "version": 0, "enabled": true}
		for k, v := range body {
			if k != "env" && k != "callers" {
				f.server[k] = v
			}
		}
		// The platform's default: on for google_wif, off for every other strategy.
		if _, set := body["named_callers_required"]; !set {
			f.server["named_callers_required"] = body["upstream_auth_strategy"] == "google_wif"
		}
		if body["upstream_auth_strategy"] == "google_wif" {
			f.server["google_wif_test_required"] = true
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.server)
	case f.server == nil:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && r.URL.Path == item:
		_ = json.NewEncoder(w).Encode(f.server)
	case r.Method == http.MethodPut && r.URL.Path == item:
		if want := fmt.Sprintf(`W/"%v"`, f.server["version"]); r.Header.Get("If-Match") != want {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.lastPut = body
		for k, v := range body {
			if k != "env" {
				f.server[k] = v
			}
		}
		if f.server["upstream_auth_strategy"] != "google_wif" {
			delete(f.server, "gcp_workload_identity_id")
			delete(f.server, "google_wif_test_required")
		}
		f.server["version"] = f.server["version"].(int) + 1
		_ = json.NewEncoder(w).Encode(f.server)
	case r.Method == http.MethodDelete && r.URL.Path == item:
		f.server = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func wifServerConfig(endpoint, body string) string {
	return fmt.Sprintf(`
provider "ferentin" {
  endpoint  = %q
  token     = "test-token"
  tenant_id = %q
}

resource "ferentin_mcp_server" "drive" {
  provider_id = %q
  endpoint    = "https://drivemcp.googleapis.com/mcp/v1"
%s
}
`, endpoint, fixtureTenantID, fakeDriveProvider, body)
}

// Create a google_wif server, rename it, reorder its callers, refuse a change
// of callers, then move it off google_wif in place.
func TestMCPServer_GoogleWifLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeWifServers{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	wif := func(name, callers string) string {
		return `
  name                     = "` + name + `"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"
  callers                  = ` + callers
	}
	addr := "ferentin_mcp_server.drive"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: wifServerConfig(srv.URL, wif("drive-reports", `["fc_a", "fc_b"]`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "auth_mode", "agent"),
					resource.TestCheckResourceAttr(addr, "google_wif_test_required", "true"),
					resource.TestCheckResourceAttr(addr, "callers.#", "2"),
					resource.TestCheckResourceAttr(addr, "named_callers_required", "true"),
				),
			},
			{
				// A rename sends none of the fields the platform's google_wif
				// rules read, so it is not re-validated against the identity.
				Config: wifServerConfig(srv.URL, wif("drive-reports-2", `["fc_a", "fc_b"]`)),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, k := range []string{"endpoint", "gcp_workload_identity_id", "auth_mode",
						"upstream_auth_strategy", "deployment_mode", "upstream_scopes_override"} {
						if _, sent := fake.lastPut[k]; sent {
							return fmt.Errorf("a rename sent %s: %v", k, fake.lastPut)
						}
					}
					if fake.lastPut["name"] != "drive-reports-2" {
						return fmt.Errorf("rename not sent: %v", fake.lastPut)
					}
					return nil
				},
			},
			{
				// The same callers in another order are not a change.
				Config: wifServerConfig(srv.URL, wif("drive-reports-2", `["fc_b", "fc_a"]`)),
			},
			{
				Config:      wifServerConfig(srv.URL, wif("drive-reports-2", `["fc_b", "fc_c"]`)),
				ExpectError: regexp.MustCompile(`Callers are set at create only`),
			},
			{
				// Moving off google_wif drops the callers, in place.
				Config: wifServerConfig(srv.URL, `
  name                   = "drive-reports-2"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "server_id", fakeWifServerID),
					resource.TestCheckNoResourceAttr(addr, "gcp_workload_identity_id"),
					resource.TestCheckNoResourceAttr(addr, "callers"),
					// static_bearer is a shared credential too, so the setting stays on.
					resource.TestCheckResourceAttr(addr, "named_callers_required", "true"),
					resource.TestCheckNoResourceAttr(addr, "google_wif_test_required"),
				),
			},
		},
	})
}

// A static_bearer server that admits only named callers (ferentin-platform#3600):
// the create sends the setting and the callers, an unrelated edit leaves the
// setting out, and turning it off sends it.
func TestMCPServer_NamedCallersLifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeWifServers{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	bearer := func(name, extra string) string {
		return `
  name                   = "` + name + `"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"` + extra
	}
	addr := "ferentin_mcp_server.drive"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: wifServerConfig(srv.URL, bearer("reports", `
  named_callers_required = true
  callers                = ["fc_a"]`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "named_callers_required", "true"),
					resource.TestCheckResourceAttr(addr, "callers.#", "1"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.lastPost["named_callers_required"] != true {
							return fmt.Errorf("create did not send the setting: %v", fake.lastPost)
						}
						if c, _ := fake.lastPost["callers"].([]any); len(c) != 1 || c[0] != "fc_a" {
							return fmt.Errorf("create did not send the callers: %v", fake.lastPost)
						}
						return nil
					},
				),
			},
			{
				Config: wifServerConfig(srv.URL, bearer("reports-2", `
  named_callers_required = true
  callers                = ["fc_a"]`)),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if _, sent := fake.lastPut["named_callers_required"]; sent {
						return fmt.Errorf("an unrelated edit sent the setting: %v", fake.lastPut)
					}
					if _, sent := fake.lastPut["callers"]; sent {
						return fmt.Errorf("an update sent callers, which the platform does not take: %v", fake.lastPut)
					}
					return nil
				},
			},
			{
				Config: wifServerConfig(srv.URL, bearer("reports-2", `
  named_callers_required = true
  callers                = ["fc_a", "fc_b"]`)),
				ExpectError: regexp.MustCompile(`Callers are set at create only`),
			},
			{
				Config: wifServerConfig(srv.URL, bearer("reports-2", `
  named_callers_required = false`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "named_callers_required", "false"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.lastPut["named_callers_required"] != false {
							return fmt.Errorf("turning it off did not send it: %v", fake.lastPut)
						}
						return nil
					},
				),
			},
		},
	})
}

func namedCallersTestEnv(t *testing.T) (*fakeWifServers, *httptest.Server) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeWifServers{}
	return fake, httptest.NewServer(fake)
}

func lastPutSent(fake *fakeWifServers, key string, want any) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if got, sent := fake.lastPut[key]; !sent || got != want {
			return fmt.Errorf("the update sent %s=%v (sent=%v), want %v: %v", key, got, sent, want, fake.lastPut)
		}
		return nil
	}
}

// A google_wif server turned off outside Terraform, with callers in config and
// the setting unset, shows a diff and is turned back on.
func TestMCPServer_NamedCallersDriftIsRestored(t *testing.T) {
	fake, srv := namedCallersTestEnv(t)
	defer srv.Close()
	cfg := wifServerConfig(srv.URL, `
  name                     = "drive-reports"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "`+fakeGCPIdentityID+`"
  callers                  = ["fc_a"]`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.server["named_callers_required"] = false
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ferentin_mcp_server.drive", "named_callers_required", "true"),
					lastPutSent(fake, "named_callers_required", true),
				),
			},
		},
	})
}

// Turning the setting on in place sends it; moving a restricted server off the
// shared-credential strategies without turning it off is refused at plan; and
// a replacement that would drop the restriction must name callers.
func TestMCPServer_NamedCallersInPlace(t *testing.T) {
	fake, srv := namedCallersTestEnv(t)
	defer srv.Close()
	bearer := func(extra string) string {
		return wifServerConfig(srv.URL, `
  name                   = "reports"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"`+extra)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: bearer(`
  named_callers_required = false`)},
			{
				Config: bearer(`
  named_callers_required = true`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ferentin_mcp_server.drive", "named_callers_required", "true"),
					lastPutSent(fake, "named_callers_required", true),
				),
			},
			{
				// Unset now: the server keeps the setting it has.
				Config:   bearer(""),
				PlanOnly: true,
			},
			{
				Config: wifServerConfig(srv.URL, `
  name                   = "reports"
  upstream_auth_strategy = "oauth2_user"`),
				ExpectError: regexp.MustCompile(`Turn named callers off first`),
			},
			{
				// A new provider_id replaces the server; the replacement would be a
				// static_bearer server admitting any caller unless it names callers.
				Config: fmt.Sprintf(`
provider "ferentin" {
  endpoint  = %q
  token     = "test-token"
  tenant_id = %q
}

resource "ferentin_mcp_server" "drive" {
  provider_id            = %q
  endpoint               = "https://drivemcp.googleapis.com/mcp/v1"
  name                   = "reports"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"
}
`, srv.URL, fixtureTenantID, fakeSheetsProvider),
				ExpectError: regexp.MustCompile(`Missing callers`),
			},
		},
	})
}
