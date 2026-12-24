package provider

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// rateLimitErr is what an SDK sub-client returns for a 429 after retries: the
// sentinel and the *HTTPError carrying the body.
func rateLimitErr(body string) error {
	return fmt.Errorf("%w: %w", adminapi.ErrRateLimited, &adminapi.HTTPError{Status: 429, Body: body})
}

func TestAddSDKError_RateLimited(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		want, deny []string
	}{
		{
			name: "write-wide budget",
			err: rateLimitErr(`{"error":"rate_limit_exceeded","retry_after":60,` +
				`"category":"tenant_write_hourly_principal","scope":"writes"}`),
			want: []string{`"tenant_write_hourly_principal"`, "every create, update and delete",
				"lowering -parallelism does not help", "at least 1m0s"},
			deny: []string{"-parallelism=1`"},
		},
		{
			name: "a category's own window",
			err:  rateLimitErr(`{"error":"rate_limit_exceeded","retry_after":30,"category":"admin_policy_write"}`),
			want: []string{`"admin_policy_write"`, "-parallelism=1", "at least 30s"},
			deny: []string{"hourly"},
		},
		{
			name: "no body",
			err:  fmt.Errorf("wrap: %w", adminapi.ErrRateLimited),
			want: []string{"A platform rate limit was exceeded", "-parallelism=1"},
			deny: []string{"asked for at least"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var diags diag.Diagnostics
			addSDKError(&diags, "Failed to update thing", c.err)
			if len(diags) != 1 {
				t.Fatalf("want one diagnostic, got %d", len(diags))
			}
			if got := diags[0].Summary(); got != "Failed to update thing — rate-limited" {
				t.Errorf("summary = %q", got)
			}
			detail := diags[0].Detail()
			for _, w := range c.want {
				if !strings.Contains(detail, w) {
					t.Errorf("detail lacks %q:\n%s", w, detail)
				}
			}
			for _, d := range c.deny {
				if strings.Contains(detail, d) {
					t.Errorf("detail should not contain %q:\n%s", d, detail)
				}
			}
		})
	}
}

// A 409 for an identity still in use used to read "the name is already in
// use", which sends the reader the wrong way.
func TestAddSDKError_IdentityInUse(t *testing.T) {
	conflict := func(body string) error {
		return errors.Join(adminapi.ErrConflict, &adminapi.HTTPError{Status: 409, Body: body})
	}
	var diags diag.Diagnostics
	addSDKError(&diags, "Failed to delete identity", conflict(`{"code":"identity_in_use","total":3,"consumers":[`+
		`{"type":"llm_provider","name":"vertex-prod","id":"66666666-6666-4666-8666-666666666666"}]}`))
	got := diags[0].Summary() + diags[0].Detail()
	for _, want := range []string{"still in use", `llm provider "vertex-prod"`, "2 more that this client may not read"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in: %s", want, got)
		}
	}
	diags = nil
	addSDKError(&diags, "Failed to create identity", conflict(`{"message":"name taken"}`))
	if !strings.Contains(diags[0].Summary(), "conflict with existing resource") {
		t.Errorf("an ordinary 409 reads %q", diags[0].Summary())
	}
}
