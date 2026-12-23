package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const fakeLocalServerID = "44444444-4444-4444-8444-444444444444"

// fakeLocalSetting is one server's network or containment setting, with the
// platform's rules: If-Match over the setting's own version, 0 when never set,
// hosts normalized to lower case, and an inherited setting shown in mode and
// hosts while own_mode says inherit.
type fakeLocalSetting struct {
	mu      sync.Mutex
	own     map[string]any
	version int
	matches []string
}

func (f *fakeLocalSetting) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if !strings.HasSuffix(r.URL.Path, "/mcp-local-servers/"+fakeLocalServerID+"/network") &&
		!strings.HasSuffix(r.URL.Path, "/mcp-local-servers/"+fakeLocalServerID+"/containment") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPut {
		match := r.Header.Get("If-Match")
		f.matches = append(f.matches, match)
		if match != fmt.Sprintf(`W/"%d"`, f.version) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.version++
		f.own = body
		if hosts, ok := body["hosts"].([]any); ok {
			for i, h := range hosts {
				hosts[i] = strings.ToLower(h.(string))
			}
		}
		if body["mode"] == localSettingInherit {
			f.own = nil
		}
	}
	out := map[string]any{"server_id": fakeLocalServerID, "version": f.version, "own_mode": localSettingInherit,
		"mode": "enforce", "hosts": []string{"inherited.example"}, "read": []string{"~/inherited"}}
	if f.own != nil {
		out["own_mode"], out["mode"] = f.own["mode"], f.own["mode"]
		for _, k := range []string{"hosts", "read", "write", "services"} {
			out[k] = []any{}
			if v := f.own[k]; v != nil {
				out[k] = v
			}
		}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeLocalSetting) destroyed(writes int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.own != nil || len(f.matches) != writes {
			return fmt.Errorf("after destroy: own setting %v, writes %v", f.own, f.matches)
		}
		return nil
	}
}

func TestMCPLocalServerNetwork_Lifecycle(t *testing.T) {
	fake := &fakeLocalSetting{}
	block := hermeticProvider(t, fake)
	cfg := func(body string) string {
		return block + "resource \"ferentin_mcp_local_server_network\" \"n\" {\n  server_id = \"" + fakeLocalServerID + "\"\n" + body + "\n}\n"
	}
	addr := "ferentin_mcp_local_server_network.n"
	reporting := cfg(`mode = "report"
  hosts = ["API.example.com", "*.example.net"]`)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             fake.destroyed(6),
		Steps: []resource.TestStep{
			{ // The platform's spelling differs, and nothing is left to plan.
				Config: reporting,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckTypeSetElemAttr(addr, "hosts.*", "API.example.com"),
					resource.TestCheckTypeSetElemAttr(addr, "stored_hosts.*", "api.example.com")),
			},
			{ // Loopback only is not the same as no list.
				Config: cfg("mode = \"enforce\"\n  hosts = []"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "hosts.#", "0"),
					resource.TestCheckResourceAttr(addr, "version", "2")),
			},
			{ // A change made in the console is drift.
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.version++
					fake.own["hosts"] = []any{"console.example"}
				},
				Config: cfg("mode = \"enforce\"\n  hosts = []"),
				Check:  resource.TestCheckResourceAttr(addr, "version", "4"),
			},
			{Config: cfg(`mode = "off"`), Check: resource.TestCheckNoResourceAttr(addr, "hosts.#")},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true, ImportStateId: fixtureTenantID + "/" + fakeLocalServerID},
			{ // Given up in the console: planned as a create again.
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.version++
					fake.own = nil
				},
				Config: reporting,
				Check:  resource.TestCheckResourceAttr(addr, "mode", "report"),
			},
		},
	})
}

func TestMCPLocalServerContainment_Lifecycle(t *testing.T) {
	fake := &fakeLocalSetting{}
	block := hermeticProvider(t, fake)
	cfg := func(body string) string {
		return block + "resource \"ferentin_mcp_local_server_containment\" \"c\" {\n  server_id = \"" + fakeLocalServerID + "\"\n" + body + "\n}\n"
	}
	addr := "ferentin_mcp_local_server_containment.c"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             fake.destroyed(4),
		Steps: []resource.TestStep{
			{
				Config: cfg("mode = \"report\"\n  read = [\"~/Documents/reports\"]\n  write = []"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "read.#", "1"),
					resource.TestCheckResourceAttr(addr, "write.#", "0"),
					resource.TestCheckNoResourceAttr(addr, "services.#")),
			},
			{Config: cfg(`mode = "enforce"`), Check: resource.TestCheckNoResourceAttr(addr, "read.#")},
			{Config: cfg(`mode = "off"`), Check: resource.TestCheckResourceAttr(addr, "version", "3")},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true, ImportStateId: fixtureTenantID + "/" + fakeLocalServerID},
		},
	})
}

func TestMCPLocalServerSettings_Refusals(t *testing.T) {
	fake := &fakeLocalSetting{version: 1, own: map[string]any{"mode": "off"}}
	block := hermeticProvider(t, fake)
	for name, tc := range map[string]struct{ kind, body, want string }{
		"already set":        {"network", `mode = "off"`, `(?s)already has a network setting.*terraform import`},
		"already contained":  {"containment", `mode = "off"`, `(?s)already has a containment setting`},
		"enforce, no hosts":  {"network", `mode = "enforce"`, `Missing hosts`},
		"off with hosts":     {"network", "mode = \"off\"\n  hosts = [\"a.example\"]", `hosts is not used`},
		"off with a folder":  {"containment", "mode = \"off\"\n  read = [\"/srv\"]", `read is not used`},
		"inherit is destroy": {"network", `mode = "inherit"`, `(?s)mode.*must be one of`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: block + fmt.Sprintf("resource \"ferentin_mcp_local_server_%s\" \"x\" {\n  server_id = %q\n  %s\n}\n",
						tc.kind, fakeLocalServerID, tc.body),
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
}
