# Look up a vendor in the OTEL sink catalog by slug. The catalog lists vendors
# (arize, datadog, grafana, honeycomb, langfuse, langsmith, newrelic); a
# generic OTLP collector needs no catalog entry.
data "ferentin_otel_sink_provider" "honeycomb" {
  slug = "honeycomb"
}

output "honeycomb_name" {
  value = data.ferentin_otel_sink_provider.honeycomb.display_name
}
