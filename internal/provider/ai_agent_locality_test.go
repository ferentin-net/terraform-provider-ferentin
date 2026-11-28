package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

const localityTestAgentID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

// localityServer answers the locality endpoint with stored as the override
// ("" for none, "404" for a platform without the endpoint) and records PUTs.
func localityServer(t *testing.T, stored string) (*AIAgentResource, *[]string) {
	t.Helper()
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stored == "403" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/oidc-clients/"+localityTestAgentID+"/mcp-client-locality") || stored == "404" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			puts = append(puts, string(b))
			stored = "cloud"
		}
		if stored == "" {
			_, _ = w.Write([]byte(`{"client_id":"fc_x"}`))
			return
		}
		_, _ = w.Write([]byte(`{"client_id":"fc_x","override":"` + stored + `"}`))
	}))
	t.Cleanup(srv.Close)
	sdk, err := adminapi.NewWithToken(adminapi.SDKOptions{Endpoint: srv.URL, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return &AIAgentResource{sdk: sdk, tenantID: fixtureTenantID}, &puts
}

func TestSyncLocality(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		stored  string
		want    types.String
		wantPut bool
		got     types.String
		wantErr bool
	}{
		"read only, none":              {"", types.StringNull(), false, types.StringNull(), false},
		"read only, device":            {"device", types.StringNull(), false, types.StringValue("device"), false},
		"already as configured":        {"cloud", types.StringValue("cloud"), false, types.StringValue("cloud"), false},
		"cleared by a redirect change": {"", types.StringValue("cloud"), true, types.StringValue("cloud"), false},
		"older platform, unset":        {"404", types.StringNull(), false, types.StringNull(), false},
		"older platform, configured":   {"404", types.StringValue("cloud"), false, types.StringNull(), true},
		"no clients:r, unset":          {"403", types.StringNull(), false, types.StringNull(), false},
		"no clients:r, configured":     {"403", types.StringValue("cloud"), false, types.StringNull(), true},
	} {
		r, puts := localityServer(t, tc.stored)
		m := AIAgentResourceModel{AgentID: types.StringValue(localityTestAgentID)}
		var d diag.Diagnostics
		r.syncLocality(ctx, fixtureTenantID, tc.want, &m, &d)
		if d.HasError() != tc.wantErr {
			t.Errorf("%s: diags = %v, want error %v", name, d, tc.wantErr)
		}
		if (len(*puts) > 0) != tc.wantPut {
			t.Errorf("%s: puts = %v, want a put %v", name, *puts, tc.wantPut)
		}
		if tc.wantPut && !strings.Contains((*puts)[0], `"locality":"cloud"`) {
			t.Errorf("%s: put body = %s", name, (*puts)[0])
		}
		if !m.MCPClientLocality.Equal(tc.got) {
			t.Errorf("%s: locality = %v, want %v", name, m.MCPClientLocality, tc.got)
		}
	}
}
