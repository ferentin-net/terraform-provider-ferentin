package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	fakeGCPIdentityID  = "6d1f0c2e-3b4a-4c5d-8e6f-7a8b9c0d1e2f"
	fakeDriveProvider  = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	fakeSheetsProvider = "1b2c3d4e-5f6a-4b7c-8d9e-0f1a2b3c4d5e"
)

// fakeGCPIdentities is an in-memory admin API for one keyless Google identity
// that applies the platform's write rules (GcpWorkloadIdentityService): PATCH
// keeps an absent field, an empty audience override clears it, and a
// privileged change needs confirmPrivilegedChange (else 409) and If-Match
// (else 428), and moves configVersion.
type fakeGCPIdentities struct {
	mu        sync.Mutex
	identity  map[string]any
	lastPatch map[string]any
	lastMatch string
}

func (f *fakeGCPIdentities) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := "/admin/tenants/" + fixtureTenantID + "/gcp-workload-identities"
	item := base + "/" + fakeGCPIdentityID
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodPost && r.URL.Path == base:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.identity = map[string]any{
			"id": fakeGCPIdentityID, "tenantId": fixtureTenantID, "version": 0,
			"configVersion": 1, "testRequired": true, "status": "active",
			"setup": map[string]any{
				"issuer":    "https://acme.auth.example.test/tenant/" + fixtureTenantID + "/google-wif",
				"subject":   "workload-identity:" + fakeGCPIdentityID,
				"principal": "principal://iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/ferentin/subject/workload-identity:" + fakeGCPIdentityID,
			},
		}
		for k, v := range body {
			f.identity[k] = v
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(f.identity)
	case f.identity == nil && strings.HasPrefix(r.URL.Path, item):
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && r.URL.Path == item+"/servers":
		_, _ = w.Write([]byte(`[{"id":"` + usageServerID + `","instanceName":"drive-reports","callers":["fc_reporting"],"callersNamed":true}]`))
	case r.Method == http.MethodGet && r.URL.Path == item+"/llm-providers":
		_, _ = w.Write([]byte(`[{"id":"` + fakeInstanceID + `","instanceName":"vertex-prod","providerType":"google-vertex","enabled":true}]`))
	case r.Method == http.MethodGet && r.URL.Path == item:
		_ = json.NewEncoder(w).Encode(f.identity)
	case r.Method == http.MethodPatch && r.URL.Path == item:
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.lastPatch, f.lastMatch = body, r.Header.Get("If-Match")
		privileged := f.privileged(body)
		if privileged && body["confirmPrivilegedChange"] != true {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"privileged change not confirmed"}`))
			return
		}
		if privileged && f.lastMatch == "" {
			w.WriteHeader(http.StatusPreconditionRequired)
			return
		}
		if f.lastMatch != "" && f.lastMatch != fmt.Sprintf(`W/"%v"`, f.identity["version"]) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		for k, v := range body {
			switch {
			case k == "confirmPrivilegedChange":
			case (k == "jwtAudienceOverride" || k == "description") && v == "":
				delete(f.identity, k)
			default:
				f.identity[k] = v
			}
		}
		f.identity["version"] = f.identity["version"].(int) + 1
		if privileged {
			f.identity["configVersion"] = f.identity["configVersion"].(int) + 1
			f.identity["testRequired"] = true
		}
		_ = json.NewEncoder(w).Encode(f.identity)
	case r.Method == http.MethodDelete && r.URL.Path == item:
		f.identity = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeGCPIdentities) privileged(body map[string]any) bool {
	for _, k := range []string{"wifProvider", "jwtAudienceOverride", "serviceAccountEmail", "mode", "dwdSubject"} {
		if v, sent := body[k]; sent && fmt.Sprint(v) != fmt.Sprint(f.identity[k]) {
			if k == "jwtAudienceOverride" && v == "" && f.identity[k] == nil {
				continue
			}
			return true
		}
	}
	for _, k := range []string{"scopeCeiling", "allowedProviderIds", "allowedLlmProviderTypes"} {
		had := map[string]bool{}
		for _, v := range asStrings(f.identity[k]) {
			had[v] = true
		}
		for _, v := range asStrings(body[k]) {
			if !had[v] {
				return true
			}
		}
	}
	return false
}

func asStrings(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, fmt.Sprint(i))
	}
	sort.Strings(out)
	return out
}

func (f *fakeGCPIdentities) check(fn func(patch map[string]any, ifMatch string, identity map[string]any) error) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		return fn(f.lastPatch, f.lastMatch, f.identity)
	}
}

func gcpIdentityConfig(endpoint, body string) string {
	return fmt.Sprintf(`
provider "ferentin" {
  endpoint  = %q
  token     = "test-token"
  tenant_id = %q
}

resource "ferentin_gcp_workload_identity" "drive" {
  name                  = "drive-robot"
  wif_provider          = "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/ferentin/providers/drive-robot"
  service_account_email = "ferentin-drive@acme-prod.iam.gserviceaccount.com"
  mode                  = "domain_delegation"
  allowed_provider_ids  = [%q]
%s
}
`, endpoint, fixtureTenantID, fakeDriveProvider, body)
}

// Create, a plain edit, a privileged edit refused at plan and then confirmed,
// clearing the audience override, and import: each step must leave nothing to
// plan, and every update must carry If-Match.
func TestGCPWorkloadIdentity_Lifecycle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	fake := &fakeGCPIdentities{}
	srv := httptest.NewServer(fake)
	defer srv.Close()

	const scopes = `scope_ceiling = ["https://www.googleapis.com/auth/drive.readonly"]`
	created := `
  description           = "Reads the reporting folder"
  dwd_subject           = "ferentin-robot@acme.example"
  jwt_audience_override = "https://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/ferentin/providers/drive-robot"
  ` + scopes
	renamed := strings.Replace(created, "Reads the reporting folder", "Reads the reports folder", 1)
	newUser := strings.Replace(renamed, "ferentin-robot@", "drive-robot@", 1)
	cleared := `
  dwd_subject = "drive-robot@acme.example"
  ` + scopes

	addr := "ferentin_gcp_workload_identity.drive"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: gcpIdentityConfig(srv.URL, created),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "identity_id", fakeGCPIdentityID),
					resource.TestCheckResourceAttr(addr, "status", "active"),
					resource.TestCheckResourceAttr(addr, "test_required", "true"),
					resource.TestCheckResourceAttr(addr, "setup.subject", "workload-identity:"+fakeGCPIdentityID),
				),
			},
			{
				// Not privileged: no confirmation needed, If-Match still sent.
				Config: gcpIdentityConfig(srv.URL, renamed),
				Check: fake.check(func(patch map[string]any, ifMatch string, _ map[string]any) error {
					if ifMatch != `W/"0"` {
						return fmt.Errorf("If-Match = %q, want W/\"0\"", ifMatch)
					}
					if _, sent := patch["confirmPrivilegedChange"]; sent {
						return fmt.Errorf("a plain edit sent confirmPrivilegedChange: %v", patch)
					}
					return nil
				}),
			},
			{
				// Privileged, unconfirmed: refused at plan, naming the server it pauses.
				Config:      gcpIdentityConfig(srv.URL, newUser),
				ExpectError: regexp.MustCompile(`(?s)privileged change.*drive-reports.*fc_reporting`),
			},
			{
				Config: gcpIdentityConfig(srv.URL, newUser+"\n  confirm_privileged_change = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "dwd_subject", "drive-robot@acme.example"),
					resource.TestCheckResourceAttr(addr, "config_version", "2"),
					resource.TestCheckNoResourceAttr(addr, "confirm_privileged_change"),
					fake.check(func(patch map[string]any, ifMatch string, _ map[string]any) error {
						if patch["confirmPrivilegedChange"] != true || ifMatch != `W/"1"` {
							return fmt.Errorf("confirmed change sent %v with If-Match %q", patch, ifMatch)
						}
						return nil
					}),
				),
			},
			{
				// Removing the override and the description clears both (the
				// override is privileged, so confirmed again).
				Config: gcpIdentityConfig(srv.URL, cleared+"\n  confirm_privileged_change = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "jwt_audience_override"),
					resource.TestCheckNoResourceAttr(addr, "description"),
					fake.check(func(patch map[string]any, _ string, identity map[string]any) error {
						if patch["jwtAudienceOverride"] != "" || patch["description"] != "" {
							return fmt.Errorf("not cleared: sent override %v, description %v",
								patch["jwtAudienceOverride"], patch["description"])
						}
						return nil
					}),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateId:           fixtureTenantID + "/" + fakeGCPIdentityID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"confirm_privileged_change"},
			},
		},
	})
}

// An identity for Vertex AI only: no MCP provider, a type added as a privileged
// change, and the plan naming the LLM providers a later one pauses. A body
// that never used the field must not mention it.
func TestGCPWorkloadIdentity_LLMProviderTypes(t *testing.T) {
	fake := &fakeGCPIdentities{}
	block := hermeticProvider(t, fake)
	cfg := func(body string) string {
		return block + `
resource "ferentin_gcp_workload_identity" "vertex" {
  name                  = "vertex"
  wif_provider          = "//iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/ferentin/providers/vertex"
  service_account_email = "ferentin-vertex@acme-prod.iam.gserviceaccount.com"
  mode                  = "service_account"
  scope_ceiling         = ["https://www.googleapis.com/auth/cloud-platform"]
  allowed_provider_ids  = []
` + body + "\n}\n"
	}
	one := `  allowed_llm_provider_types = ["google-vertex"]`
	both := `  allowed_llm_provider_types = ["google-vertex", "anthropic-vertex"]`
	confirm := "\n  confirm_privileged_change = true"
	addr := "ferentin_gcp_workload_identity.vertex"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "allowed_llm_provider_types.#", "0"),
					fake.check(func(_ map[string]any, _ string, identity map[string]any) error {
						if _, sent := identity["allowedLlmProviderTypes"]; sent {
							return fmt.Errorf("create sent an empty allowedLlmProviderTypes")
						}
						return nil
					})),
			},
			{Config: cfg(one), ExpectError: regexp.MustCompile(`(?s)allowed LLM provider types.*privileged change`)},
			{Config: cfg(one + confirm), Check: resource.TestCheckResourceAttr(addr, "allowed_llm_provider_types.#", "1")},
			{Config: cfg(both), ExpectError: regexp.MustCompile(`(?s)privileged change.*vertex-prod \(google-vertex\)`)},
			{ // Removing the last one is not privileged, and is sent.
				Config: cfg(""),
				Check: fake.check(func(patch map[string]any, _ string, _ map[string]any) error {
					if v, sent := patch["allowedLlmProviderTypes"].([]any); !sent || len(v) != 0 {
						return fmt.Errorf("sent %v, want an empty list", patch["allowedLlmProviderTypes"])
					}
					return nil
				}),
			},
		},
	})
}

func TestGCPWorkloadIdentity_PlanTimeRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cases := []struct {
		name, body string
		want       *regexp.Regexp
	}{
		{"delegation without a user", `scope_ceiling = ["https://www.googleapis.com/auth/drive.readonly"]`,
			regexp.MustCompile(`needs dwd_subject`)},
		{"a scope that is not a URL", `dwd_subject = "r@acme.example"
  scope_ceiling = ["drive.readonly"]`, regexp.MustCompile(`must be a Google scope URL`)},
		{"a user with surrounding space", `dwd_subject = " r@acme.example"
  scope_ceiling = ["https://www.googleapis.com/auth/drive.readonly"]`, regexp.MustCompile(`must not be empty or start or end`)},
		{"an LLM provider on a delegated identity", `dwd_subject = "r@acme.example"
  allowed_llm_provider_types = ["google-vertex"]
  scope_ceiling = ["https://www.googleapis.com/auth/cloud-platform"]`, regexp.MustCompile(`need service_account mode`)},
		{"an LLM provider without its scope", `dwd_subject = "r@acme.example"
  allowed_llm_provider_types = ["google-vertex"]
  scope_ceiling = ["https://www.googleapis.com/auth/drive.readonly"]`, regexp.MustCompile(`Missing the Vertex AI scope`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      gcpIdentityConfig("https://127.0.0.1:1", tc.body),
					PlanOnly:    true,
					ExpectError: tc.want,
				}},
			})
		})
	}
}

func TestMCPServer_GoogleWifPlanTimeRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := func(body string) string {
		return fmt.Sprintf(`
provider "ferentin" {
  endpoint  = "https://127.0.0.1:1"
  token     = "test-token"
  tenant_id = %q
}

resource "ferentin_mcp_server" "drive" {
  provider_id = %q
  name        = "drive-reports"
%s
}
`, fixtureTenantID, fakeDriveProvider, body)
	}
	cases := []struct {
		name, body string
		want       *regexp.Regexp
	}{
		{"no identity", `endpoint = "https://drivemcp.googleapis.com/mcp/v1"
  upstream_auth_strategy = "google_wif"
  callers                = ["fc_reporting"]`, regexp.MustCompile(`Missing Google identity`)},
		{"no callers: google_wif admits only named callers by default", `endpoint = "https://drivemcp.googleapis.com/mcp/v1"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"`, regexp.MustCompile(`Missing callers`)},
		{"an endpoint off googleapis.com", `endpoint = "https://drive.example.com/mcp"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"
  callers                  = ["fc_reporting"]`, regexp.MustCompile(`Not a Google MCP endpoint`)},
		{"edge-routed", `endpoint = "https://drivemcp.googleapis.com/mcp/v1"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"
  callers                  = ["fc_reporting"]
  deployment_mode          = "edge_routed"`, regexp.MustCompile(`never edge-routed`)},
		{"callers without the setting", `endpoint = "https://mcp.example.com/mcp"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"
  callers                = ["fc_reporting"]`, regexp.MustCompile(`Callers without named callers`)},
		{"callers with the setting off", `endpoint = "https://drivemcp.googleapis.com/mcp/v1"
  upstream_auth_strategy   = "google_wif"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"
  named_callers_required   = false
  callers                  = ["fc_reporting"]`, regexp.MustCompile(`Callers without named callers`)},
		{"the setting on a per-user strategy", `endpoint = "https://mcp.example.com/mcp"
  upstream_auth_strategy = "oauth2_user"
  named_callers_required = true`, regexp.MustCompile(`Not a shared credential`)},
		{"the setting on an edge-routed server", `endpoint = "http://10.0.0.5:8080/mcp"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"
  deployment_mode        = "edge_routed"
  edge_site_id           = "site-a"
  named_callers_required = true`, regexp.MustCompile(`Not on an edge-routed server`)},
		{"the setting on at create needs callers", `endpoint = "https://drivemcp.googleapis.com/mcp/v1"
  upstream_auth_strategy = "static_bearer"
  bearer_token           = "t0ken"
  named_callers_required = true`, regexp.MustCompile(`Missing callers`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps:                    []resource.TestStep{{Config: server(tc.body), PlanOnly: true, ExpectError: tc.want}},
			})
		})
	}
}

func TestNamedCallersOnUpdate(t *testing.T) {
	list := func(v ...string) types.List { return stringSliceToList(&v) }
	ctx := t.Context()
	refused := func(state, plan MCPServerResourceModel) bool {
		resp := &fwresource.ModifyPlanResponse{}
		// Configured, so the unconfigured-setting planning is not under test here.
		namedCallersOnUpdate(ctx, state, plan, plan.NamedCallersRequired, resp)
		return resp.Diagnostics.HasError()
	}
	model := func(named types.Bool, callers types.List) MCPServerResourceModel {
		return MCPServerResourceModel{NamedCallersRequired: named, Callers: callers}
	}
	on, off := types.BoolValue(true), types.BoolValue(false)
	none := types.ListNull(types.StringType)
	if refused(model(on, none), model(on, list("a"))) {
		t.Error("an imported restricted server (no callers in state) must take the configured callers without a change")
	}
	if !refused(model(off, none), model(on, list("a"))) {
		t.Error("callers cannot restrict an existing server: the update never reads them")
	}
	if refused(model(on, list("a", "b")), model(on, list("b", "a", "a"))) {
		t.Error("the same callers in another order are not a change: the platform keeps a set")
	}
	if !refused(model(on, list("a")), model(on, list("a", "b"))) {
		t.Error("an added caller must be refused: the API would ignore it")
	}
	if refused(model(on, list("a")), model(on, none)) {
		t.Error("removing callers from the config changes nothing upstream")
	}
	if !googleWifMoveNeedsReplace(types.StringValue("oauth2_user"), types.StringValue("google_wif")) {
		t.Error("moving an existing server onto google_wif must replace it")
	}
	if googleWifMoveNeedsReplace(types.StringValue("google_wif"), types.StringValue("google_wif")) {
		t.Error("a google_wif server staying google_wif must not be replaced")
	}
}

func TestGCPPrivilegedChanges_NarrowingIsNotPrivileged(t *testing.T) {
	set := func(v ...string) types.Set { return stringSetValue(&v) }
	state := GCPWorkloadIdentityResourceModel{
		ScopeCeiling:       set("https://www.googleapis.com/auth/drive.readonly", "https://www.googleapis.com/auth/drive.file"),
		AllowedProviderIDs: set(fakeDriveProvider, fakeSheetsProvider),
	}
	plan := state
	plan.ScopeCeiling = set("https://www.googleapis.com/auth/drive.readonly")
	plan.AllowedProviderIDs = set(fakeDriveProvider)
	if changed, known := gcpPrivilegedChanges(t.Context(), state, plan); !known || len(changed) != 0 {
		t.Fatalf("narrowing reported as privileged: %v (known=%v)", changed, known)
	}
	plan.ScopeCeiling = set("https://www.googleapis.com/auth/drive.readonly", "https://www.googleapis.com/auth/drive")
	if changed, _ := gcpPrivilegedChanges(t.Context(), state, plan); len(changed) != 1 {
		t.Fatalf("an added scope must be privileged, got %v", changed)
	}
}
