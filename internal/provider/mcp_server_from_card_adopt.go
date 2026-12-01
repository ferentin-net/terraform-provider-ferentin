package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// The platform's card import is an upsert keyed on (tenant, slug): a card
// whose slug a tenant provider already has is merged into that provider and
// its server, whoever created them. Delete removes both halves, so a create
// that silently took one over would destroy someone else's server on the
// next destroy. These helpers keep the resource to pairs it created.

// cardImportMaxPages bounds the slug lookup: 50 pages of 100 providers.
const (
	cardImportPageSize = 100
	cardImportMaxPages = 50
)

// cardSlug returns the slug the platform derives from a server card: the
// last path segment of its `name` (ServerCardDto.extractSlug), so
// "net.ferentin.mcp/threat-intel" is "threat-intel". It returns "" when the
// card does not parse or has no name; the import then refuses the card with
// its own error.
func cardSlug(cardJSON string) string {
	var card struct {
		Name *string `json:"name"`
	}
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil || card.Name == nil {
		return ""
	}
	name := *card.Name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// findTenantProviderBySlug returns the tenant-owned MCP provider whose slug
// is slug, or nil when there is none. The list's search filter matches
// display names and descriptions, not slugs, so this pages through the
// tenant's own providers (scope=tenant; system providers are never a card's
// target) and compares exactly.
func findTenantProviderBySlug(ctx context.Context, sdk *adminapi.SDKClient, tenantID, slug string) (*adminapi.MCPProvider, error) {
	scope := "tenant"
	size := int32(cardImportPageSize)
	for page := int32(1); page <= cardImportMaxPages; page++ {
		p := page
		res, err := sdk.MCPProviders().List(ctx, tenantID, &adminapi.ListMCPProvidersParams{
			Scope: &scope, Page: &p, PageSize: &size,
		})
		if err != nil {
			return nil, err
		}
		var items []adminapi.MCPProvider
		if res.Items != nil {
			items = *res.Items
		}
		for i := range items {
			if items[i].McpSlug != nil && *items[i].McpSlug == slug {
				return &items[i], nil
			}
		}
		hasNext := res.Pagination != nil && res.Pagination.HasNext != nil && *res.Pagination.HasNext
		if !hasNext || len(items) == 0 {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("listing MCP providers did not finish within %d pages of %d", cardImportMaxPages, cardImportPageSize)
}

// providerServerIDs lists the ids of the tenant's server instances bound to
// providerID, for naming the import id of a pair the resource will not take
// over. Best effort: an error yields none, and the message says how to find
// them instead.
func providerServerIDs(ctx context.Context, sdk *adminapi.SDKClient, tenantID, providerID string) []string {
	pid, err := uuid.Parse(providerID)
	if err != nil {
		return nil
	}
	size := int32(cardImportPageSize)
	res, err := sdk.MCPServers().List(ctx, tenantID, &adminapi.ListMCPServersParams{ProviderId: &pid, PageSize: &size})
	if err != nil || res.Items == nil {
		return nil
	}
	var ids []string
	for _, s := range *res.Items {
		if s.Id != nil {
			ids = append(ids, s.Id.String())
		}
	}
	return ids
}

// addCardProviderExists refuses to create a pair whose slug the tenant
// already has. wrote says whether the platform has already merged the card
// into it (the race the pre-check cannot close): the import then refreshed
// the provider's tools, prompts and resources and nothing else, since a
// re-import keeps identity, auth and edge binding.
func addCardProviderExists(diags *diag.Diagnostics, tenantID, slug, providerID string, serverIDs []string, wrote bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "This tenant already has an MCP provider with the slug %q (provider_id %s). ", slug, providerID)
	b.WriteString("Importing the card would merge it into that provider and its server, and this resource ")
	b.WriteString("would then delete both on destroy, so it does not take over a pair it did not create.\n\n")
	if wrote {
		b.WriteString("The platform had already merged the card when this was detected: it refreshed the ")
		b.WriteString("provider's tools, prompts and resources, and left its identity, auth and edge binding ")
		b.WriteString("as they were. Nothing was written to state.\n\n")
	} else {
		b.WriteString("Nothing was written.\n\n")
	}
	switch len(serverIDs) {
	case 1:
		fmt.Fprintf(&b, "To manage it with Terraform, import it:\n\n  terraform import <address> %s/%s/%s\n\n",
			tenantID, providerID, serverIDs[0])
	case 0:
		fmt.Fprintf(&b, "To manage it with Terraform, import it as %s/%s/<server_id>, with the id of its server "+
			"(ferentin_mcp_servers lists them).\n\n", tenantID, providerID)
	default:
		fmt.Fprintf(&b, "To manage it with Terraform, import it as %s/%s/<server_id>, with the id of one of its "+
			"servers: %s.\n\n", tenantID, providerID, strings.Join(serverIDs, ", "))
	}
	b.WriteString("Otherwise change the card's `name` so its slug is new.")
	diags.AddError("An MCP provider with this card's slug already exists", b.String())
}

// cardSlugChangeReplaces replaces the resource when card_json names a
// different slug. The slug is the pair's identity on the platform: a
// re-import under a new one creates a new provider, or merges into another
// one the tenant already has, and the old pair would be left behind.
func cardSlugChangeReplaces() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.IsNull() {
				return
			}
			was, now := cardSlug(req.StateValue.ValueString()), cardSlug(req.PlanValue.ValueString())
			resp.RequiresReplace = was != "" && now != "" && was != now
		},
		"Changing the card's `name` changes its slug, which is the provider's identity, and replaces the resource.",
		"Changing the card's `name` changes its slug, which is the provider's identity, and replaces the resource.",
	)
}
