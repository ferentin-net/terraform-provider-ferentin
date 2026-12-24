# Distribute agent skills to managed devices

Keep your organization's agent skills in a repository, upload each change with
Terraform, and install them into Claude Code and Codex on the device groups you
choose. A person approves every version before it reaches a device.

The walk-through, including rollback, renaming and importing, is the
[Distribute agent skills to managed devices](../../docs/guides/managed-skills.md)
guide.

## Layout

```
examples/managed-skills/
├── README.md
├── main.tf        # device groups, one skill per folder, one assignment per skill, two outputs
├── variables.tf   # which skill goes to which groups and agents
└── skills/
    ├── release-notes/SKILL.md
    └── incident-summary/
        ├── SKILL.md
        └── reference/template.md
```

To add a skill, add a folder whose `SKILL.md` has a `name`, and an entry with
the folder's name to `skills`.

## Running it

```sh
terraform init
terraform plan                                # `files` lists what would be uploaded
terraform apply
terraform output waiting_for_review
```

Then have someone else **approve the versions in the admin console**: whoever
uploads a version cannot approve it. Devices get it from there, with no second
apply. `terraform apply -refresh-only` updates the outputs.

## Sharp edges

**Every file in a skill folder goes to devices**, including files git ignores.
A `.env` file fails the plan; other secrets do not.

**Changing `name` in `SKILL.md` makes another skill.** Once the old one has an
approved version, the plan refuses it. Follow the guide's rename steps.

**Destroy deletes each skill with all its versions.** For a skill with an
approved version the client also needs `skills:publish`. Without it, destroy
removes the assignments, and so the skill from devices, and then fails.

**The example creates its device groups.** If a group exists already, import it
or replace `ferentin_device_group.team` with its ID.

**The approved-skills-only lock is left out on purpose.** It applies to the
whole tenant and takes away the skills people installed themselves. Add
[`ferentin_managed_skills_settings`](../../docs/resources/managed_skills_settings.md)
once the skills people need are assigned.

## Required scopes

`skills:r`, `skills:rw` and `skills:distribute` for the skills, and
`devices:groups:rw` for the groups. A tenant administrator holds them. The
built-in `ferentin.iac.*` roles hold no `skills:*` scope, so add those to the
service account itself, as the guide's
[Give a service account the scopes](../../docs/guides/managed-skills.md#give-a-service-account-the-scopes)
section shows.
