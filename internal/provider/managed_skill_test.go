package provider

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	fakeSkillID       = "11111111-1111-4111-8111-111111111111"
	fakeAssignmentID  = "33333333-3333-4333-8333-333333333333"
	fakeDeviceGroupID = "55555555-5555-4555-8555-555555555555"
)

func fakeSkillVersionID(n int) string { return fmt.Sprintf("22222222-2222-4222-8222-%012d", n) }

// fakeSkills is an in-memory admin API for one managed skill with the
// platform's upload rules: a new name makes a skill, identical live content is
// 409, a skillId whose name differs is 400, and creates answer 201.
type fakeSkills struct {
	mu           sync.Mutex
	name         string
	versions     []map[string]any
	assignment   map[string]any
	approvedOnly bool
	status       string // the skill's own status, "published" or not
	uploads      []map[string]any
	writes       []string
}

func (f *fakeSkills) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tenant := "/admin/tenants/" + fixtureTenantID
	skill := tenant + "/managed-skills/" + fakeSkillID
	w.Header().Set("Content-Type", "application/json")
	reply := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	var body map[string]any
	if r.Method != http.MethodGet {
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.writes = append(f.writes, r.Method+" "+strings.TrimPrefix(r.URL.Path, tenant))
	}

	switch r.Method + " " + r.URL.Path {
	case "GET " + tenant + "/skills":
		items := []any{}
		if f.name != "" {
			items = append(items, map[string]any{"id": fakeSkillID, "slug": f.name, "version_count": len(f.versions), "status": f.status,
				"latest_version": map[string]any{"versionNumber": len(f.versions), "status": "draft"}})
		}
		// A skill for Ferentin's own agents, which is not a managed one.
		items = append(items, map[string]any{"id": fakeAssignmentID, "slug": "console-only", "version_count": 0})
		reply(200, map[string]any{"items": items})
	case "POST " + tenant + "/managed-skills/upload":
		files, name := []skillFile{}, ""
		for _, raw := range body["files"].([]any) {
			m := raw.(map[string]any)
			content, _ := base64.StdEncoding.DecodeString(m["contentBase64"].(string))
			files = append(files, skillFile{path: m["path"].(string), content: content, executable: m["executable"] == true})
			if m["path"] == skillMdFile {
				name, _ = skillNameFrom(content)
			}
		}
		if body["skillId"] != nil && name != f.name {
			reply(400, map[string]any{"message": "name mismatch"})
			return
		}
		digest, _ := skillDigest(files)
		for _, v := range f.versions {
			if v["contentSha256"] == digest && v["status"] != "revoked" {
				reply(409, map[string]any{"message": fmt.Sprintf("already version %v", v["versionNumber"])})
				return
			}
		}
		f.name = name
		f.uploads = append(f.uploads, body)
		n := len(f.versions) + 1
		v := map[string]any{"id": fakeSkillVersionID(n), "skillId": fakeSkillID, "skillName": name, "versionNumber": n,
			"contentSha256": digest, "status": "draft", "scanState": "pending", "approvalRequirement": "scan_pending",
			"fileCount": len(files)}
		f.versions = append(f.versions, v)
		reply(201, v)
	case "GET " + skill + "/versions":
		if f.name == "" {
			reply(404, map[string]any{})
			return
		}
		reply(200, f.versions)
	case "DELETE " + tenant + "/skills/" + fakeSkillID:
		if f.assignment != nil {
			reply(409, map[string]any{"message": "assigned"})
			return
		}
		// The platform's rule for a client without skills:publish.
		for _, v := range f.versions {
			if v["status"] == "approved" || f.status == "published" {
				reply(403, map[string]any{"message": "Deleting it needs skills:publish."})
				return
			}
		}
		f.name, f.versions = "", nil
		w.WriteHeader(204)
	case "GET " + skill + "/assignments":
		if f.assignment == nil {
			reply(200, []any{})
			return
		}
		reply(200, []any{f.assignment})
	case "POST " + skill + "/assignments", "PUT " + skill + "/assignments/" + fakeAssignmentID:
		body["id"], body["skillId"] = fakeAssignmentID, fakeSkillID
		f.assignment = body
		if r.Method == http.MethodPost {
			reply(201, body)
			return
		}
		reply(200, body)
	case "DELETE " + skill + "/assignments/" + fakeAssignmentID:
		f.assignment = nil
		w.WriteHeader(204)
	case "GET " + tenant + "/managed-skills/settings":
		reply(200, map[string]any{"approvedOnly": f.approvedOnly})
	case "PUT " + tenant + "/managed-skills/settings":
		f.approvedOnly = body["approvedOnly"].(bool)
		reply(200, map[string]any{"approvedOnly": f.approvedOnly, "sectionVersion": 3})
	default:
		reply(404, map[string]any{"message": r.Method + " " + r.URL.Path})
	}
}

func (f *fakeSkills) check(fn func() error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		return fn()
	}
}

// hermeticProvider keeps a developer's own FERENTIN_* settings and profile out
// of a fake-server test, and returns the provider block for it.
func hermeticProvider(t *testing.T, h http.Handler) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FERENTIN_ENDPOINT", "FERENTIN_TOKEN", "FERENTIN_PROFILE", "FERENTIN_TENANT_ID",
		"FERENTIN_CLIENT_ID", "FERENTIN_CLIENT_SECRET", "FERENTIN_INSECURE_SKIP_VERIFY"} {
		t.Setenv(k, "")
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return fmt.Sprintf("provider \"ferentin\" {\n  endpoint = %q\n  token = \"test-token\"\n  tenant_id = %q\n}\n",
		srv.URL, fixtureTenantID)
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const testSkillMd = "---\nname: release-notes\ndescription: Write release notes.\n---\nBody.\n"

func TestManagedSkill_Lifecycle(t *testing.T) {
	fake := &fakeSkills{}
	block := hermeticProvider(t, fake)
	dir := writeSkill(t, map[string]string{"SKILL.md": testSkillMd, "scripts/run.sh*": "#!/bin/sh\n"})
	md := filepath.Join(dir, "SKILL.md")
	skill := func(extra string) string {
		return block + fmt.Sprintf("resource \"ferentin_managed_skill\" \"s\" {\n  source_dir = %q\n%s\n}\n", dir, extra)
	}
	assigned := skill("") + `
resource "ferentin_managed_skill_assignment" "a" {
  skill_id         = ferentin_managed_skill.s.skill_id
  agents           = ["claude_code", "codex"]
  device_group_ids = ["` + fakeDeviceGroupID + `"]
}
data "ferentin_managed_skills" "all" {
  depends_on = [ferentin_managed_skill.s]
}
data "ferentin_managed_skill_versions" "s" {
  skill_id = ferentin_managed_skill.s.skill_id
}
`
	addr, asg := "ferentin_managed_skill.s", "ferentin_managed_skill_assignment.a"
	uploads := func(want int) resource.TestCheckFunc {
		return fake.check(func() error {
			if len(fake.uploads) != want {
				return fmt.Errorf("%d uploads, want %d", len(fake.uploads), want)
			}
			return nil
		})
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: fake.check(func() error {
			if fake.name != "" || fake.assignment != nil {
				return fmt.Errorf("left behind: skill %q, assignment %v", fake.name, fake.assignment)
			}
			return nil
		}),
		Steps: []resource.TestStep{
			{
				Config: skill(`note = "first"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "skill_id", fakeSkillID),
					resource.TestCheckResourceAttr(addr, "name", "release-notes"),
					resource.TestCheckResourceAttr(addr, "version_number", "1"),
					resource.TestCheckResourceAttr(addr, "status", "draft"),
					resource.TestCheckResourceAttr(addr, "file_count", "2"),
					resource.TestCheckResourceAttr(addr, "files.#", "2"),
					resource.TestCheckResourceAttr(addr, "files.1", "scripts/run.sh"),
					fake.check(func() error {
						if fake.uploads[0]["note"] != "first" || fake.uploads[0]["skillId"] != nil {
							return fmt.Errorf("first upload sent %v", fake.uploads[0])
						}
						return nil
					}),
				),
			},
			{ // A note alone uploads nothing.
				Config: skill(`note = "second"`),
				Check: resource.ComposeAggregateTestCheckFunc(uploads(1),
					resource.TestCheckResourceAttr(addr, "note", "second"),
					resource.TestCheckResourceAttr(addr, "version_id", fakeSkillVersionID(1))),
			},
			{ // The same config with an edited file uploads version 2.
				PreConfig: func() { writeFile(t, md, testSkillMd+"More.\n") },
				Config:    skill(`note = "second"`),
				Check: resource.ComposeAggregateTestCheckFunc(uploads(2),
					resource.TestCheckResourceAttr(addr, "version_number", "2"),
					fake.check(func() error {
						if fake.uploads[1]["skillId"] != fakeSkillID {
							return fmt.Errorf("version 2 not tied to the skill: %v", fake.uploads[1]["skillId"])
						}
						return nil
					})),
			},
			{ // Back to version 1's files: follow version 1, upload nothing.
				PreConfig: func() { writeFile(t, md, testSkillMd) },
				Config:    skill(""),
				Check: resource.ComposeAggregateTestCheckFunc(uploads(2),
					resource.TestCheckResourceAttr(addr, "version_number", "1"),
					resource.TestCheckResourceAttr(addr, "latest_version_number", "2")),
			},
			{
				Config: assigned,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(asg, "mode", "required"),
					resource.TestCheckResourceAttr(asg, "agents.#", "2"),
					resource.TestCheckNoResourceAttr(asg, "version_id"),
					resource.TestCheckResourceAttr("data.ferentin_managed_skills.all", "skills.#", "1"),
					resource.TestCheckResourceAttr("data.ferentin_managed_skills.all", "skills.0.import_id", fixtureTenantID+"/"+fakeSkillID),
					resource.TestCheckResourceAttr("data.ferentin_managed_skill_versions.s", "versions.0.version_number", "2"),
				),
			},
			{
				ResourceName: asg, ImportState: true, ImportStateVerify: true,
				ImportStateId: fixtureTenantID + "/" + fakeSkillID + "/" + fakeAssignmentID,
			},
			{ // Assignment edit is a PUT, not a replacement.
				Config: strings.Replace(assigned, `["claude_code", "codex"]`, `["codex"]`+"\n  mode = \"off\"", 1),
				Check: fake.check(func() error {
					if last := fake.writes[len(fake.writes)-1]; !strings.HasPrefix(last, "PUT ") {
						return fmt.Errorf("last write %s", last)
					}
					if fake.assignment["mode"] != "off" {
						return fmt.Errorf("assignment %v", fake.assignment)
					}
					return nil
				}),
			},
			{ // A new name in SKILL.md is another skill: delete and create.
				PreConfig: func() { writeFile(t, md, strings.Replace(testSkillMd, "release-notes", "changelog", 1)) },
				Config:    assigned,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "name", "changelog"),
					resource.TestCheckResourceAttr(addr, "version_number", "1")),
			},
		},
	})
}

// Replacing a skill devices have would remove its assignment and then fail to
// delete it, so the plan refuses the new name before anything is written.
func TestManagedSkill_RenameRefusedOnceInUse(t *testing.T) {
	for name, use := range map[string]func(*fakeSkills){
		"approved, then edited": func(f *fakeSkills) {
			// The latest version is a draft: an older approved one still counts.
			f.versions[0]["status"] = "approved"
			f.versions = append(f.versions, map[string]any{"id": fakeSkillVersionID(2), "skillId": fakeSkillID,
				"skillName": f.name, "versionNumber": 2, "status": "draft", "contentSha256": "other"})
		},
		"published": func(f *fakeSkills) { f.status = "published" },
	} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeSkills{}
			block := hermeticProvider(t, fake)
			dir := writeSkill(t, map[string]string{"SKILL.md": testSkillMd})
			md := filepath.Join(dir, "SKILL.md")
			cfg := block + fmt.Sprintf(`
resource "ferentin_managed_skill" "s" {
  source_dir = %q
}
resource "ferentin_managed_skill_assignment" "a" {
  skill_id         = ferentin_managed_skill.s.skill_id
  agents           = ["codex"]
  device_group_ids = [%q]
}
`, dir, fakeDeviceGroupID)
			writes := 0
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: cfg},
					{
						PreConfig: func() {
							fake.mu.Lock()
							defer fake.mu.Unlock()
							use(fake)
							writes = len(fake.writes)
							writeFile(t, md, strings.Replace(testSkillMd, "release-notes", "changelog", 1))
						},
						Config:      cfg,
						ExpectError: regexp.MustCompile(`(?s)would take it off\s+devices.*rename it safely`),
					},
					{ // The old name again: nothing was written, and nothing is lost.
						PreConfig: func() {
							fake.mu.Lock()
							defer fake.mu.Unlock()
							if len(fake.writes) != writes || fake.assignment == nil {
								t.Errorf("the refused rename wrote %v", fake.writes[writes:])
							}
							fake.status, fake.versions[0]["status"] = "", "draft" // so the test can clean up
							writeFile(t, md, testSkillMd)
						},
						Config: cfg,
					},
				},
			})
		})
	}
}

// Without skills:publish the guide's way out is to delete the skill in the
// admin console and then apply without its resource.
func TestManagedSkill_DeletedInConsole(t *testing.T) {
	fake := &fakeSkills{}
	block := hermeticProvider(t, fake)
	dir := writeSkill(t, map[string]string{"SKILL.md": testSkillMd})
	cfg := block + fmt.Sprintf("resource \"ferentin_managed_skill\" \"s\" {\n  source_dir = %q\n}\n", dir)
	locked := func(f func()) func() {
		return func() {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			f()
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{ // Without skills:publish an approved skill cannot be deleted here.
				PreConfig:   locked(func() { fake.versions[0]["status"] = "approved" }),
				Config:      block,
				ExpectError: regexp.MustCompile(`Delete it in the admin console`),
			},
			{ // Deleted there, it leaves the state with no state command.
				PreConfig: locked(func() { fake.name, fake.versions, fake.writes = "", nil, nil }),
				Config:    block,
				Check: func(s *terraform.State) error {
					if n := len(s.RootModule().Resources); n != 0 {
						return fmt.Errorf("%d resources left in state", n)
					}
					return fake.check(func() error {
						if len(fake.writes) != 0 {
							return fmt.Errorf("wrote %v", fake.writes)
						}
						return nil
					})(s)
				},
			},
		},
	})
}

// An upload under an existing name would quietly add a version to a skill
// someone else made. Importing it is the way in, and uploads nothing when the
// files are the same.
func TestManagedSkill_ExistingNameNeedsImport(t *testing.T) {
	dir := writeSkill(t, map[string]string{"SKILL.md": testSkillMd})
	tree, err := readSkillTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeSkills{name: "release-notes", versions: []map[string]any{{"id": fakeSkillVersionID(1),
		"skillId": fakeSkillID, "skillName": "release-notes", "versionNumber": 1, "status": "approved",
		"contentSha256": tree.digest}}}
	block := hermeticProvider(t, fake)
	cfg := block + fmt.Sprintf("resource \"ferentin_managed_skill\" \"s\" {\n  source_dir = %q\n}\n", dir)
	importBlock := fmt.Sprintf("import {\n  to = ferentin_managed_skill.s\n  id = \"%s/%s\"\n}\n", fixtureTenantID, fakeSkillID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg, ExpectError: regexp.MustCompile(`(?s)already has a skill named.*terraform import`)},
			{Config: cfg + importBlock, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ferentin_managed_skill.s", "status", "approved"),
				fake.check(func() error {
					if len(fake.uploads) != 0 {
						return fmt.Errorf("import uploaded %d versions", len(fake.uploads))
					}
					fake.versions[0]["status"] = "draft" // so the test can clean up
					return nil
				}))},
		},
	})
}

func TestManagedSkill_BrokenFolderFailsThePlan(t *testing.T) {
	block := hermeticProvider(t, &fakeSkills{})
	dir := writeSkill(t, map[string]string{"README.md": "x"})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:   block + fmt.Sprintf("resource \"ferentin_managed_skill\" \"s\" {\n  source_dir = %q\n}\n", dir),
			PlanOnly: true, ExpectError: regexp.MustCompile(`has no\s+SKILL.md`),
		}},
	})
}

func TestManagedSkillsSettings_DestroyLeavesTheLock(t *testing.T) {
	fake := &fakeSkills{}
	block := hermeticProvider(t, fake)
	cfg := func(v string) string {
		return block + "resource \"ferentin_managed_skills_settings\" \"this\" {\n  approved_only = " + v + "\n}\n"
	}
	addr := "ferentin_managed_skills_settings.this"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: fake.check(func() error {
			if !fake.approvedOnly || len(fake.writes) != 2 {
				return fmt.Errorf("destroy wrote: %v (lock %t)", fake.writes, fake.approvedOnly)
			}
			return nil
		}),
		Steps: []resource.TestStep{
			{Config: cfg("false"), Check: resource.TestCheckResourceAttr(addr, "approved_only", "false")},
			{Config: cfg("true"), Check: resource.TestCheckResourceAttr(addr, "section_version", "3"),
				ExpectNonEmptyPlan: false},
		},
	})
}
