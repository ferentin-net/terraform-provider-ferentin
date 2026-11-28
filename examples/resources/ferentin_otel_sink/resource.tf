# A vendor sink from the OTEL sink catalog. The provider slug ties the sink to
# the catalog entry; its credentials travel as headers, which the platform
# stores encrypted and never returns.
data "ferentin_otel_sink_provider" "honeycomb" {
  slug = "honeycomb"
}

variable "honeycomb_api_key" {
  type        = string
  description = "Honeycomb ingest API key."
  sensitive   = true
}

resource "ferentin_otel_sink" "honeycomb" {
  name      = "honeycomb-traces"
  endpoint  = "https://api.honeycomb.io"
  sink_type = "OTLP_HTTP"

  provider_slug = data.ferentin_otel_sink_provider.honeycomb.slug
  protocol      = "HTTP"
  compression   = "gzip"
  auth_type     = "api_key"

  headers = {
    "x-honeycomb-team" = var.honeycomb_api_key
  }

  tags = {
    env = "prod"
  }
}

# A generic OTLP collector needs no catalog entry: leave provider_slug unset.
resource "ferentin_otel_sink" "collector" {
  name      = "primary-otlp"
  endpoint  = "https://otel-collector.example.com:4318"
  sink_type = "OTLP_HTTP"

  protocol    = "HTTP"
  compression = "gzip"
  timeout     = "30s"
  enabled     = true

  headers = {
    "X-Tenant" = "acme"
  }

  tags = {
    env = "prod"
  }
}
