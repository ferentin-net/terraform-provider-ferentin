package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

const (
	cardTestProviderID = "019e0ee6-2f02-74ba-b4c4-076d1a6eeb8f"
	cardTestServerID   = "08158ba3-04e6-4a23-8439-7f4b359a4483"
	cardTestCard       = `{"name":"net.ferentin.mcp/threat-intel","title":"Threat Intel","version":"0.1.0"}`
)

func TestCardSlug(t *testing.T) {
	for card, want := range map[string]string{
		`{"name":"net.ferentin.mcp/threat-intel"}`: "threat-intel",
		`{"name":"io.github.acme/tools/search"}`:   "search",
		`{"name":"bare"}`:                          "bare",
		`{"title":"no name"}`:                      "",
		`not json`:                                 "",
	} {
		if got := cardSlug(card); got != want {
			t.Errorf("cardSlug(%s) = %q, want %q", card, got, want)
		}
	}
}

// cardServer fakes the three endpoints Create touches. providers is the
// tenant's provider list split into pages; action is what the import
// reports. It records the requests it saw.
type cardServer struct {
	mu       sync.Mutex
	imports  int
	scopes   []string
	pages    [][]string // per page, the provider slugs (ids are derived)
	action   string
	servers  string // JSON items for the server list
	provider string // provider id the import returns
}

func (c *cardServer) handler(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasSuffix(r.URL.Path, "/mcp-providers/import-server-card"):
		c.imports++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"importResult":{"action":"` + c.action + `"},` +
			`"provider":{"id":"` + c.provider + `","mcpSlug":"threat-intel"},` +
			`"instance":{"id":"` + cardTestServerID + `","name":"threat-intel-1"}}`))
	case strings.HasSuffix(r.URL.Path, "/mcp-providers") && r.Method == http.MethodGet:
		c.scopes = append(c.scopes, r.URL.Query().Get("scope"))
		page := 1
		if p := r.URL.Query().Get("page"); p == "2" {
			page = 2
		}
		var items []string
		if page <= len(c.pages) {
			for _, slug := range c.pages[page-1] {
				id := "aaaaaaaa-0000-4000-8000-00000000000" + string(rune('0'+page))
				if slug == "threat-intel" {
					id = cardTestProviderID
				}
				items = append(items, `{"id":"`+id+`","mcpSlug":"`+slug+`"}`)
			}
		}
		hasNext := "false"
		if page < len(c.pages) {
			hasNext = "true"
		}
		_, _ = w.Write([]byte(`{"items":[` + strings.Join(items, ",") + `],"pagination":{"hasNext":` + hasNext + `}}`))
	case strings.HasSuffix(r.URL.Path, "/mcp-servers") && r.Method == http.MethodGet:
		_, _ = w.Write([]byte(`{"items":[` + c.servers + `],"pagination":{"hasNext":false}}`))
	case strings.Contains(r.URL.Path, "/mcp-servers/"):
		_, _ = w.Write([]byte(`{"id":"` + cardTestServerID + `","name":"threat-intel-1"}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (c *cardServer) create(t *testing.T) *resource.CreateResponse {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(c.handler))
	t.Cleanup(srv.Close)
	sdk, err := adminapi.NewWithToken(adminapi.SDKOptions{Endpoint: srv.URL, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	sr := &resource.SchemaResponse{}
	NewMCPServerFromCardResource().Schema(context.Background(), resource.SchemaRequest{}, sr)
	s := sr.Schema
	plan := tfsdk.Plan{Schema: s, Raw: endpointRuleValue(t, s, map[string]tftypes.Value{
		"card_json": tftypes.NewValue(tftypes.String, cardTestCard),
	})}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	(&MCPServerFromCardResource{sdk: sdk, tenantID: fixtureTenantID}).Create(context.Background(),
		resource.CreateRequest{Plan: plan}, resp)
	return resp
}

// The tenant already has the slug (on the second page): Create refuses before
// importing, names the import id, and saves no state.
func TestMCPServerFromCardCreate_RefusesExistingSlug(t *testing.T) {
	c := &cardServer{
		pages:   [][]string{{"other"}, {"threat-intel"}},
		servers: `{"id":"` + cardTestServerID + `"}`,
	}
	resp := c.create(t)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Create took over an existing provider; want an error")
	}
	if c.imports != 0 {
		t.Errorf("Create posted the card %d times; the refusal must come before any write", c.imports)
	}
	for _, s := range c.scopes {
		if s != "tenant" {
			t.Errorf("provider lookup used scope=%q, want tenant", s)
		}
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	wantID := fixtureTenantID + "/" + cardTestProviderID + "/" + cardTestServerID
	if !strings.Contains(detail, wantID) || !strings.Contains(detail, "Nothing was written.") {
		t.Errorf("detail does not name the import id %s, or claims a write:\n%s", wantID, detail)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("Create saved state for a pair it did not create; destroy would delete it")
	}
}

// The race: the lookup found nothing, but the import merged into a pair
// another writer created meanwhile. Create refuses and saves no state.
func TestMCPServerFromCardCreate_RefusesMergedImport(t *testing.T) {
	for action, wrote := range map[string]bool{"refreshed": true, "updated": true, "unchanged": false} {
		c := &cardServer{pages: [][]string{{"other"}}, action: action, provider: cardTestProviderID}
		resp := c.create(t)
		if !resp.Diagnostics.HasError() {
			t.Fatalf("%s: Create accepted an import that merged into an existing pair", action)
		}
		if !resp.State.Raw.IsNull() {
			t.Errorf("%s: Create saved state for a pair it did not create", action)
		}
		detail := resp.Diagnostics.Errors()[0].Detail()
		if got := strings.Contains(detail, "had already merged the card"); got != wrote {
			t.Errorf("%s: detail says the card was merged = %v, want %v:\n%s", action, got, wrote, detail)
		}
	}
}

func TestMCPServerFromCardCreate_CreatesNewSlug(t *testing.T) {
	c := &cardServer{pages: [][]string{{"other"}}, action: "created", provider: cardTestProviderID}
	resp := c.create(t)
	if resp.Diagnostics.HasError() {
		t.Fatalf("create: %v", resp.Diagnostics)
	}
	if c.imports != 1 {
		t.Errorf("imports = %d, want 1", c.imports)
	}
	var pid types.String
	resp.Diagnostics.Append(resp.State.GetAttribute(context.Background(), path.Root("provider_id"), &pid)...)
	if pid.ValueString() != cardTestProviderID {
		t.Errorf("provider_id = %s, want %s", pid, cardTestProviderID)
	}
}

func TestCardSlugChangeReplaces(t *testing.T) {
	other := `{"name":"net.ferentin.mcp/other"}`
	sameSlugNewVersion := `{"name":"net.ferentin.mcp/threat-intel","version":"0.2.0"}`
	for name, tc := range map[string]struct {
		state, plan types.String
		want        bool
	}{
		"slug changes":        {types.StringValue(cardTestCard), types.StringValue(other), true},
		"same slug, new body": {types.StringValue(cardTestCard), types.StringValue(sameSlugNewVersion), false},
		"create":              {types.StringNull(), types.StringValue(cardTestCard), false},
		"unknown plan":        {types.StringValue(cardTestCard), types.StringUnknown(), false},
	} {
		resp := &planmodifier.StringResponse{PlanValue: tc.plan}
		req := planmodifier.StringRequest{StateValue: tc.state, PlanValue: tc.plan, Path: path.Root("card_json")}
		// RequiresReplaceIf skips a resource being created or destroyed, which
		// it reads off State/Plan.Raw: give it non-null ones.
		req.State = tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})}
		req.Plan = tfsdk.Plan{Raw: tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})}
		cardSlugChangeReplaces().PlanModifyString(context.Background(), req, resp)
		if resp.RequiresReplace != tc.want {
			t.Errorf("%s: RequiresReplace = %v, want %v", name, resp.RequiresReplace, tc.want)
		}
	}
}
