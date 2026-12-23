package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

const fakeInstanceID = "66666666-6666-4666-8666-666666666666"

// fakeLLMInstance applies the two PATCH rules that matter here: provider_config
// replaces the stored map whole, and leaving workload_identity clears the
// identity while an absent one is otherwise kept.
type fakeLLMInstance struct {
	mu        sync.Mutex
	row       map[string]any
	lastPatch map[string]any
}

func (f *fakeLLMInstance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	var body map[string]any
	if r.Method != http.MethodGet {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	item := strings.HasSuffix(r.URL.Path, "/"+fakeInstanceID)
	switch {
	case r.Method == http.MethodPost && !item:
		body["id"] = fakeInstanceID
		f.row = body
		w.WriteHeader(http.StatusCreated)
	case item && f.row == nil:
		w.WriteHeader(http.StatusNotFound)
		return
	case r.Method == http.MethodGet:
	case r.Method == http.MethodPatch || r.Method == http.MethodPut:
		f.lastPatch = body
		for k, v := range body {
			f.row[k] = v
		}
		if f.row["auth_type"] != llmAuthWorkloadIdentity {
			delete(f.row, "gcp_workload_identity_id")
		}
	case r.Method == http.MethodDelete:
		f.row = nil
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	_ = json.NewEncoder(w).Encode(f.row)
}

func (f *fakeLLMInstance) check(fn func(patch, row map[string]any) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		return fn(f.lastPatch, f.row)
	}
}

func TestLLMProvider_VertexWorkloadIdentity(t *testing.T) {
	fake := &fakeLLMInstance{}
	block := hermeticProvider(t, fake)
	cfg := func(body string) string {
		return block + "resource \"ferentin_llm_provider\" \"v\" {\n  provider_type = \"google-vertex\"\n  instance_name = \"vertex\"\n" + body + "\n}\n"
	}
	keyless := `
  auth_type                = "workload_identity"
  gcp_workload_identity_id = "` + fakeGCPIdentityID + `"
  google_project_id        = "acme-prod"
  google_location          = "global"
`
	constrained := cfg(strings.Replace(keyless, `"global"`, `"us-central1"`, 1) +
		"  model_constraints = {\n    mode   = \"allowlist\"\n    models = [\"gemini-x\"]\n  }\n")
	addr := "ferentin_llm_provider.v"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg(keyless),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "gcp_workload_identity_id", fakeGCPIdentityID),
					resource.TestCheckResourceAttr(addr, "google_project_id", "acme-prod")),
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateId: fixtureTenantID + "/" + fakeInstanceID,
			},
			{ // No managed key changed: the map is not sent, so nothing in it can be lost.
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.row["provider_config"].(map[string]any)["console_only"] = "kept"
				},
				Config: cfg(keyless + "  description = \"Vertex\"\n"),
				Check: fake.check(func(patch, _ map[string]any) error {
					if _, sent := patch["provider_config"]; sent {
						return fmt.Errorf("sent an unchanged provider_config: %v", patch)
					}
					return nil
				}),
			},
			{ // One key changed: the others stay, managed or not.
				Config: constrained,
				Check: fake.check(func(_, row map[string]any) error {
					pc := row["provider_config"].(map[string]any)
					if pc["console_only"] != "kept" || pc["google_project_id"] != "acme-prod" ||
						pc["google_location"] != "us-central1" || pc["model_constraints"] == nil {
						return fmt.Errorf("provider_config = %v", pc)
					}
					return nil
				}),
			},
			{ // The restriction removed in the console comes back.
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					delete(fake.row["provider_config"].(map[string]any), "model_constraints")
				},
				Config: constrained,
				Check: fake.check(func(_, row map[string]any) error {
					if row["provider_config"].(map[string]any)["model_constraints"] == nil {
						return fmt.Errorf("model_constraints not restored: %v", row)
					}
					return nil
				}),
			},
			{ // Off the identity: it is cleared, the project stays, the constraint goes.
				Config: cfg(`  auth_type = "attached_service_account"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "gcp_workload_identity_id"),
					resource.TestCheckNoResourceAttr(addr, "model_constraints.mode"),
					resource.TestCheckResourceAttr(addr, "google_project_id", "acme-prod")),
			},
		},
	})
}

func TestLLMProvider_VertexPlanTimeRules(t *testing.T) {
	block := hermeticProvider(t, &fakeLLMInstance{})
	id := `gcp_workload_identity_id = "` + fakeGCPIdentityID + `"`
	for name, tc := range map[string]struct{ body, want string }{
		"no identity": {`provider_type = "google-vertex"
  auth_type = "workload_identity"
  google_project_id = "p"
  google_location = "global"`, `Missing gcp_workload_identity_id`},
		"no location": {`provider_type = "anthropic-vertex"
  auth_type = "workload_identity"
  google_project_id = "p"
  ` + id, `Missing google_location`},
		"a key as well": {`provider_type = "google-vertex"
  auth_type = "workload_identity"
  api_key = "k"
  google_project_id = "p"
  google_location = "global"
  ` + id, `api_key is not used`},
		"a service account key": {`provider_type = "google-vertex"
  auth_type = "service_account_key"
  credentials = "{}"`, `service_account_key does not work`},
		"another provider": {`provider_type = "anthropic"
  auth_type = "api_key"
  ` + id, `gcp_workload_identity_id is not used here`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:   block + "resource \"ferentin_llm_provider\" \"v\" {\n  instance_name = \"v\"\n  " + tc.body + "\n}\n",
					PlanOnly: true, ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}

// A Bedrock instance keeps its role in provider_config, which the resource
// does not read back. Changing the constraints must not drop it.
func TestMergeProviderConfig_KeepsUnmanagedKeys(t *testing.T) {
	stored := map[string]any{"role_arn": "arn", "aws_region": "us-east-1", "model_constraints": map[string]any{"mode": "all"}}
	got, err := mergeProviderConfig(t.Context(), &stored, LLMProviderResourceModel{})
	if err != nil {
		t.Fatal(err)
	}
	if got["role_arn"] != "arn" || got["aws_region"] != "us-east-1" || got["model_constraints"] != nil {
		t.Errorf("merged = %v", got)
	}
	if stored["model_constraints"] == nil {
		t.Error("merge edited the map it was given")
	}
}

// The platform refuses a Vertex request that carries the withdrawn "WIF"
// label; Bedrock reads its label at call time, so losing it breaks the row.
func TestMergeProviderConfig_AuthTypeLabel(t *testing.T) {
	for _, tc := range []struct {
		provider, auth, label string
		kept                  bool
	}{
		{"google-vertex", "workload_identity", "WIF", false},
		{"anthropic-vertex", "attached_service_account", "WIF", false},
		{"amazon-bedrock", "", "IAM_ROLE_ARN", true},
	} {
		got, err := mergeProviderConfig(t.Context(), &map[string]any{"auth_type": tc.label},
			LLMProviderResourceModel{ProviderType: types.StringValue(tc.provider), AuthType: types.StringValue(tc.auth)})
		if err != nil {
			t.Fatal(err)
		}
		if (got["auth_type"] != nil) != tc.kept {
			t.Errorf("%s %s: merged = %v", tc.provider, tc.auth, got)
		}
	}
}

func TestLLMInstanceToModel_ProviderTypeAfterImport(t *testing.T) {
	pt := "openai"
	if m := llmInstanceToModel(fixtureTenantID, LLMProviderResourceModel{}, &adminapi.LLMProviderInstance{ProviderType: &pt}); m.ProviderType.ValueString() != pt {
		t.Errorf("provider_type = %v; a null one plans a replacement after import", m.ProviderType)
	}
}
