---
page_title: "Distribute agent skills to managed devices"
subcategory: "Guides"
description: |-
  Keep your organization's agent skills in a repository, upload them with Terraform, have a person approve each version, and install them into Claude Code and Codex on managed devices.
---

# Distribute agent skills to managed devices

Keep your organization's agent skills in a repository and let Terraform upload each change. Ferentin scans it, a person approves it, and the endpoint agent installs it into Claude Code and Codex on the device groups you choose.

| Step | Who | Where |
| --- | --- | --- |
| Upload a version | Terraform | [`ferentin_managed_skill`](../resources/managed_skill.md) |
| Review and approve it | A person other than the uploader | The admin console |
| Choose who gets it | Terraform | [`ferentin_managed_skill_assignment`](../resources/managed_skill_assignment.md) |
| Allow only managed skills (optional) | Terraform | [`ferentin_managed_skills_settings`](../resources/managed_skills_settings.md) |

The configuration is the [`managed-skills`](https://github.com/ferentin-net/terraform-provider-ferentin/tree/main/examples/managed-skills) example, which uploads every folder under `skills/` and assigns each one to device groups.

## Before you start

- Devices enrolled and running the Ferentin endpoint agent **1.6.73 or later** on macOS or Linux.
- The tenant has the skills feature on.
- The provider signs in as a principal that holds `skills:r`, `skills:rw` and `skills:distribute`. A tenant administrator does. The built-in `ferentin.iac.*` roles do not, so a service account needs the scopes [added to it](#give-a-service-account-the-scopes), or it is refused with 403. Whoever uploads a version cannot approve it, so have someone else review. Deleting a skill that is published or has an approved version also needs `skills:publish`, which a service account [should not have](#give-a-service-account-the-scopes). Without it, `terraform destroy` removes the assignments and then fails on the skill.
- Each skill is a folder with a `SKILL.md` at its top level, whose frontmatter has a `name` in lower-case words joined by hyphens.

## Give a service account the scopes

A service account gets the scopes of its role and any listed on the account itself. The admin console has no field for that list, so an administrator who holds `clients:rw`, as a tenant administrator does, sets it through the admin API. The provider needs no change: it receives the new scopes the next time it signs in.

Get an administrator's access token with the Ferentin CLI. `admin elevate` opens the browser, and the token it gives lasts only a short time:

```sh
ferentin login
ferentin admin elevate
ADMIN_TOKEN="$(ferentin token)"
```

A session from `ferentin login --dpop` does not work here, because `curl` cannot prove that it holds the token's key.

Then read the account's record, add the scopes and send it back:

```sh
# CLIENT_ID is the service account's client ID.
api="${FERENTIN_ENDPOINT:-https://api.ferentin.net}/admin/tenants/$FERENTIN_TENANT_ID/oidc-clients"

curl -fsS -H "Authorization: Bearer $ADMIN_TOKEN" "$api/by-client-id/$CLIENT_ID" > client.json

jq '.scopes = ((.scopes // []) + ["skills:r", "skills:rw", "skills:distribute"] | unique)' \
  client.json > updated.json

curl -fsS -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -H "If-Match: W/\"$(jq -r .version client.json)\"" \
  --data @updated.json "$api/$(jq -r .id client.json)"
```

If someone changed the account in between, the update is refused with 412. Start again from the first `curl`.

~> Send the whole record back, as above, not only `scopes`. The update replaces the record: leaving out `roleId` removes the account's role, and other fields left out, such as the description, signing keys, workload identity and policy bindings, are cleared too.

!> Do not give `skills:publish` to an account that a pipeline uses. Anyone who can use its credentials could upload a skill as themselves and approve it as the account, which defeats the review by a second person. The scope also allows publishing, unpublishing and archiving skills. Without it, Terraform cannot delete an approved skill: delete that one in the admin console, then remove its resource and apply.

## Upload and assign a skill

```terraform
resource "ferentin_managed_skill" "release_notes" {
  source_dir = "${path.module}/skills/release-notes"
}

resource "ferentin_managed_skill_assignment" "release_notes" {
  skill_id         = ferentin_managed_skill.release_notes.skill_id
  agents           = ["claude_code", "codex"]
  device_group_ids = [ferentin_device_group.engineering.group_id]
}
```

The first apply uploads version 1 as a draft and warns that it needs approval. The assignment exists from then on, but sends nothing until a version is approved: its `resolved_version_id` is null.

## Ship a change

1. Edit the skill's files and open a pull request. The plan shows a new `content_sha256`.
2. Merge and apply. Terraform uploads the next version as a draft. Devices keep the approved one.
3. A reviewer approves the version in the admin console, which rolls it out to every assignment that has no `version_id`.

There is no further apply after the approval. The next plan refreshes `status` and `resolved_version_number`.

Every file in the folder is uploaded, including files that git ignores, so check `files` in the plan. A `.env` file fails the plan.

## Rename a skill

A new `name` in `SKILL.md` is another skill, with its own review. Once the old one has an approved version, the plan refuses the change, because devices would lose the skill until the new one is approved. Instead:

1. Copy the folder, change `name` in the copy, and add a second `ferentin_managed_skill` for it.
2. Apply, and have the new skill approved.
3. Point the assignments' `skill_id` at the new skill and apply. Changing `skill_id` replaces the assignment.
4. Delete the old skill in the admin console, then remove its resource and apply. Do not apply in between: while the resource is still in the configuration, an apply uploads the old skill again. If your client holds `skills:publish`, skip the console step.

## Go back to an earlier version

Reverting the files does not roll devices back. Terraform follows the earlier version again without uploading it, but an assignment with no `version_id` still sends the approved version with the highest number. Do one of these:

- Set the assignment's `version_id` to the earlier version, from [`ferentin_managed_skill_versions`](../data-sources/managed_skill_versions.md).
- Revoke the later version in the admin console. Revoking also deletes any assignment pinned to it.

## Bring in skills that already exist

[`ferentin_managed_skills`](../data-sources/managed_skills.md) lists every managed skill with its `import_id`. Put the skill's files in your repository, then import it:

```terraform
import {
  to = ferentin_managed_skill.release_notes
  id = "<tenant_id>/<skill_id>"
}
```

If the files match the newest version, nothing is uploaded. Terraform refuses to create a skill whose name the tenant already has, because the upload would add a version to someone else's skill.

## Allow only managed skills

`approved_only = true` asks every device in the tenant to lock the agents that support it to managed skills, so people lose the ones they installed themselves. Devices apply the lock on macOS only. Assign the skills they need first. Destroying the resource leaves the lock on; apply `approved_only = false` to turn it off.

## The complete configuration

```terraform
# Distribute agent skills to managed devices: upload every skill folder under
# skills/, and send each one to the device groups that should have it.
#
# `terraform apply` uploads a new version as a DRAFT. It reaches devices only
# after a person other than the uploader approves it in the admin console, which
# Terraform cannot do for you. No second apply is needed after the approval.

terraform {
  required_version = ">= 1.11.1"

  required_providers {
    ferentin = {
      source  = "ferentin-net/ferentin"
      version = "~> 0.1"
    }
  }
}

provider "ferentin" {
  # endpoint + tenant_id auto-default. See the root README for auth options.
  # Needs `skills:r`, `skills:rw` and `skills:distribute`, which the built-in
  # ferentin.iac.* roles do not hold, and `devices:groups:rw`.
  profile = var.profile
}

resource "ferentin_device_group" "team" {
  for_each = toset(flatten([for s in var.skills : s.device_groups]))

  name = each.value
}

# One skill per folder. Editing any file in a folder plans its next version,
# and `files` in the plan lists everything that would be uploaded.
resource "ferentin_managed_skill" "this" {
  for_each = var.skills

  source_dir = "${path.module}/skills/${each.key}"
}

# With no version_id, the assignment follows the latest approved version, so
# approving a version is what rolls it out.
resource "ferentin_managed_skill_assignment" "this" {
  for_each = var.skills

  skill_id         = ferentin_managed_skill.this[each.key].skill_id
  agents           = each.value.agents
  device_group_ids = [for g in each.value.device_groups : ferentin_device_group.team[g].group_id]
}

output "waiting_for_review" {
  description = "Skills whose uploaded version still needs approval in the admin console."
  value = {
    for k, s in ferentin_managed_skill.this : k => "version ${s.version_number}" if s.status == "draft"
  }
}

output "on_devices" {
  description = "The version number each skill's devices are sent now. Null until a version is approved."
  value       = { for k, a in ferentin_managed_skill_assignment.this : k => a.resolved_version_number }
}
```

The variables, which say who gets each skill, are in the example's [`variables.tf`](https://github.com/ferentin-net/terraform-provider-ferentin/blob/main/examples/managed-skills/variables.tf).
