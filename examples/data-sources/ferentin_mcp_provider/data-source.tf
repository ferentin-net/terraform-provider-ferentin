# Singular — one global catalog entry by id. The id comes from the plural
# data source, matched on the provider's slug.
data "ferentin_mcp_providers" "all" {}

data "ferentin_mcp_provider" "salesforce" {
  provider_id = one([for p in data.ferentin_mcp_providers.all.providers : p.provider_id if p.slug == "salesforce"])
}

output "salesforce_display_name" {
  value = data.ferentin_mcp_provider.salesforce.display_name
}
