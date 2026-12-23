package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSkill writes files into a new folder; a path ending in "*" is executable.
func writeSkill(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(p, "*") {
			p, mode = strings.TrimSuffix(p, "*"), 0o755
		}
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The vector the platform pins in ManagedSkillTreeTest, which reproduces the
// digest devices compute. If this drifts, every plan shows a change.
func TestReadSkillTree_DigestMatchesPlatform(t *testing.T) {
	dir := writeSkill(t, map[string]string{
		"SKILL.md":            "---\nname: pdf\ndescription: Read PDFs.\n---\nRead PDFs.\n",
		"scripts/extract.py*": "print('hi')\n",
		"reference/forms.md":  "# Forms\n",
		// None of these is part of the skill.
		".DS_Store":           "x",
		"reference/.DS_Store": "x",
		"__MACOSX/._SKILL.md": "x",
		".git/HEAD":           "ref: refs/heads/main\n",
		"scripts/__pycache__/extract.cpython-314.pyc": "x",
		"scripts/.git/objects":                        "x",
	})
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	tree, err := readSkillTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := "6d395a7653498c4866c1f7525a9cc4cf81fcde38673ffddd03897425d28f658b"; tree.digest != want {
		t.Errorf("digest = %s, want %s", tree.digest, want)
	}
	if tree.name != "pdf" || len(tree.files) != 3 || len(*tree.uploadFiles()) != 3 {
		t.Errorf("name %q, %d files", tree.name, len(tree.files))
	}
}

func TestReadSkillTree_Refusals(t *testing.T) {
	const md = "---\nname: pdf\n---\n"
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"no SKILL.md":      {map[string]string{"docs/SKILL.md": md}, "no SKILL.md"},
		"no frontmatter":   {map[string]string{"SKILL.md": "# PDF\n"}, "does not start with YAML"},
		"open frontmatter": {map[string]string{"SKILL.md": "---\nname: pdf\n"}, "not closed"},
		"no name":          {map[string]string{"SKILL.md": "---\ndescription: x\n---\n"}, `name ""`},
		"upper-case name":  {map[string]string{"SKILL.md": "---\nname: PDF\n---\n"}, `name "PDF"`},
		"odd character":    {map[string]string{"SKILL.md": md, "a#b.md": ""}, "character outside"},
		"reserved name":    {map[string]string{"SKILL.md": md, ".ferentin-x/a": ""}, "endpoint agent"},
		"too deep":         {map[string]string{"SKILL.md": md, strings.Repeat("d/", 16) + "f": ""}, "folders deep"},
		"secrets":          {map[string]string{"SKILL.md": md, "scripts/.env": ""}, "file of secrets"},
		"local secrets":    {map[string]string{"SKILL.md": md, ".env.local": ""}, "file of secrets"},
		"long file name":   {map[string]string{"SKILL.md": md, strings.Repeat("f", 101): ""}, "too long to store"},
		"long folders":     {map[string]string{"SKILL.md": md, strings.Repeat(strings.Repeat("d", 79)+"/", 2) + strings.Repeat("f", 21): ""}, "too long to store"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := readSkillTree(writeSkill(t, tc.files))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		dir := writeSkill(t, map[string]string{"SKILL.md": md})
		if err := os.Symlink("/etc/hosts", filepath.Join(dir, "hosts")); err != nil {
			t.Fatal(err)
		}
		if _, err := readSkillTree(dir); err == nil || !strings.Contains(err.Error(), "is a link") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("case clash", func(t *testing.T) {
		if _, err := skillDigest([]skillFile{{path: "a/x"}, {path: "A/y"}}); err == nil {
			t.Error("a and A accepted side by side")
		}
	})
}

func TestReadSkillTree_AcceptsLimits(t *testing.T) {
	d := strings.Repeat("d", 77) + "/" + strings.Repeat("e", 76) + "/"
	if _, err := readSkillTree(writeSkill(t, map[string]string{"SKILL.md": "---\nname: pdf\n---\n",
		".env.example": "", d + strings.Repeat("f", 100): ""})); err != nil {
		t.Error(err)
	}
}

func TestSkillNameFrom(t *testing.T) {
	for _, md := range []string{
		"---\nname: a-b\n---\nbody", "---\r\nname: \"a-b\" # the slug\r\n---\r\n", "\xef\xbb\xbf---\ndescription: |\n  name: other\nname: a-b\n---",
	} {
		if got, err := skillNameFrom([]byte(md)); err != nil || got != "a-b" {
			t.Errorf("%q: %q, %v", md, got, err)
		}
	}
}
