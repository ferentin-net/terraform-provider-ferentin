# Google Drive without a key

Add Google Drive from the Ferentin catalog for AI agents that run as service
accounts, reading Drive as one Workspace robot user. No Google key or secret
exists anywhere: Ferentin mints every token through a keyless Google identity.

See the [keyless Google Drive guide](../../docs/guides/google-drive-keyless.md).

```sh
terraform init
terraform apply -var-file=acme.tfvars
# A Workspace super admin authorizes the delegation_client_id output for the
# delegation_scopes output, then:
terraform apply -var-file=acme.tfvars -var workspace_delegation_granted=true
```

`acme.tfvars` holds `google_project_id`, `google_project_number` and
`workspace_robot_user`. The Ferentin profile needs `idps:rw`, `mcp:servers:rw`,
`policy:rw` and `clients:rw`; the Google credentials need to create service
accounts, custom roles and workload identity pools in the project.
