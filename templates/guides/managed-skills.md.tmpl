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

## Before you start

- The tenant has the skills feature on.
- The provider signs in as a principal that holds `skills:r`, `skills:rw` and `skills:distribute`. A tenant administrator does. The built-in `ferentin.iac.*` roles do not, so a service account with only those roles is refused with 403. Whoever uploads a version cannot approve it, so have someone else review. Deleting a skill that is published or has an approved version also needs `skills:publish`. Without it, `terraform destroy` removes the assignments and then fails on the skill.
- Each skill is a folder with a `SKILL.md` at its top level, whose frontmatter has a `name` in lower-case words joined by hyphens.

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
4. Remove the old resource. Its client needs `skills:publish`; otherwise delete the skill in the admin console and run `terraform state rm`.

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

`approved_only = true` asks every device in the tenant to lock the agents that support it to managed skills, so people lose the ones they installed themselves. Assign the skills they need first. Destroying the resource leaves the lock on; apply `approved_only = false` to turn it off.
