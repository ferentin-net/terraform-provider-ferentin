package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccManagedSkill_basic uploads a skill, uploads a second version, and
// assigns the skill to a device group that holds no device. Nothing is
// approved, so no device could install it either way.
//
// ferentin_managed_skills_settings has no acceptance test on purpose: its lock
// is tenant-wide, and would take skills away on every device in the tenant.
//
// The client needs skills:r, skills:rw and skills:distribute, which no built-in
// IaC role holds, so it skips on a 403 unless FERENTIN_ACC_IDENTITY_SCOPES=1.
func TestAccManagedSkill_basic(t *testing.T) {
	name := "tf-acc-" + strings.ToLower(randomSuffix(t))
	md := "---\nname: " + name + "\ndescription: Provider acceptance test.\n---\nSafe to delete.\n"
	dir := writeSkill(t, map[string]string{"SKILL.md": md, "scripts/run.sh*": "#!/bin/sh\nexit 0\n"})
	cfg := providerBlock() + fmt.Sprintf(`
resource "ferentin_managed_skill" "test" {
  source_dir = %[1]q
}

resource "ferentin_device_group" "test" {
  name = %[2]q
}

resource "ferentin_managed_skill_assignment" "test" {
  skill_id         = ferentin_managed_skill.test.skill_id
  agents           = ["claude_code"]
  device_group_ids = [ferentin_device_group.test.group_id]
}
`, dir, name)
	addr := "ferentin_managed_skill.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		ErrorCheck:               skipIfForbidden(t, "skills:rw"),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "name", name),
					resource.TestCheckResourceAttr(addr, "version_number", "1"),
					resource.TestCheckResourceAttr(addr, "status", "draft"),
					resource.TestCheckNoResourceAttr("ferentin_managed_skill_assignment.test", "resolved_version_id"),
				),
			},
			{
				PreConfig: func() { writeFile(t, dir+"/SKILL.md", md+"More.\n") },
				Config:    cfg,
				Check:     resource.TestCheckResourceAttr(addr, "version_number", "2"),
			},
			{ // Back to version 1's files: the platform answers 409, and the resource follows version 1.
				PreConfig: func() { writeFile(t, dir+"/SKILL.md", md) },
				Config:    cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "version_number", "1"),
					resource.TestCheckResourceAttr(addr, "latest_version_number", "2")),
			},
		},
	})
}
