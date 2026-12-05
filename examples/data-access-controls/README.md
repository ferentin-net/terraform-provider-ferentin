# Data Access Controls

Confine a team's AI agents to the customer folders, channels, records and pages
they work on, inside Google Drive, Slack, Salesforce and Notion. Each policy
narrows one connector server with `resource_scopes`, and `team_servers` grants
the team the servers without rules, so a report-only rollout leaves their
access as it is.

See the [Data Access Controls guide](../../docs/guides/data-access-controls.md).

```sh
terraform init
terraform apply -var-file=tenant.tfvars   # mode = "report_only" by default
# read the audit trail, then:
terraform apply -var-file=tenant.tfvars -var mode=enforce
```

`tenant.tfvars` holds the four server UUIDs and the Notion page ids.
