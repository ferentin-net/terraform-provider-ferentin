package provider

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// The platform's own bounds on a managed skill's files (admin-api
// ManagedSkillTree), checked at plan time. The platform checks again.
const (
	skillMaxEntries   = 2048
	skillMaxTreeBytes = 32 << 20
	skillMaxFileBytes = 16 << 20
	skillMaxPathBytes = 255
	skillMaxDepth     = 16
	skillMdFile       = "SKILL.md"

	// The platform stores a version as a ustar archive: a path's last part goes
	// in a 100-byte field and the folders above it in a 155-byte one.
	skillMaxNameBytes   = 100
	skillMaxPrefixBytes = 155
)

var (
	skillPathSegment = regexp.MustCompile(`^[A-Za-z0-9._+@=,~-]([A-Za-z0-9._+@=,~ -]{0,253}[A-Za-z0-9._+@=,~-])?$`)
	skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// skillTree is a skill folder as read from disk.
type skillTree struct {
	name   string // SKILL.md's frontmatter name, which is the skill's slug
	files  []skillFile
	digest string
}

type skillFile struct {
	path       string // slash-separated, relative to the folder
	content    []byte
	executable bool
}

// readSkillTree reads a skill folder and computes the digest the platform and
// the devices compute for it.
//
// Left out: .git, .DS_Store and __MACOSX (the platform drops the last two from
// a zip as well), __pycache__, and empty folders, which git does not carry, so
// that the same commit has the same digest in every checkout. A .env file is
// refused rather than left out: skipping it silently would hide that a secret
// sits in a folder meant for every device.
func readSkillTree(dir string) (*skillTree, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", dir)
	}

	t := &skillTree{}
	total := int64(0)
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		switch d.Name() {
		case ".git", "__MACOSX", "__pycache__":
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		case ".DS_Store":
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%q is a link or a special file; a skill holds only regular files and folders", rel)
		}
		if isEnvFile(d.Name()) {
			return fmt.Errorf("%q looks like a file of secrets, and every file here is installed on devices. "+
				"Move it out of the skill folder", rel)
		}
		if err := checkSkillPath(rel); err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > skillMaxFileBytes {
			return fmt.Errorf("%q is larger than %d MiB", rel, skillMaxFileBytes>>20)
		}
		if total += fi.Size(); total > skillMaxTreeBytes {
			return fmt.Errorf("the skill's files add up to more than %d MiB", skillMaxTreeBytes>>20)
		}
		if len(t.files) >= skillMaxEntries {
			return fmt.Errorf("the skill has more than %d files and folders", skillMaxEntries)
		}
		content, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t.files = append(t.files, skillFile{path: rel, content: content, executable: fi.Mode()&0o111 != 0})
		return nil
	})
	if err != nil {
		return nil, err
	}

	var skillMd []byte
	for _, f := range t.files {
		if f.path == skillMdFile {
			skillMd = f.content
		}
	}
	if skillMd == nil {
		return nil, fmt.Errorf("%s has no %s at its top level", dir, skillMdFile)
	}
	if t.name, err = skillNameFrom(skillMd); err != nil {
		return nil, err
	}
	if t.digest, err = skillDigest(t.files); err != nil {
		return nil, err
	}
	return t, nil
}

// isEnvFile matches .env, .envrc, .env.local and the like, but not the
// templates people commit on purpose.
func isEnvFile(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case ".env.example", ".env.sample", ".env.template":
		return false
	}
	return lower == ".env" || lower == ".envrc" || strings.HasPrefix(lower, ".env.")
}

// fitsArchive reports whether the platform can store the path, which for a
// folder ends in a slash.
func fitsArchive(p string) bool {
	if len(p) <= skillMaxNameBytes {
		return true
	}
	for i := min(skillMaxPrefixBytes, len(p)-1); i > 0; i-- {
		if rest := len(p) - i - 1; p[i] == '/' && rest > 0 && rest <= skillMaxNameBytes {
			return true
		}
	}
	return false
}

func checkSkillPath(rel string) error {
	if len(rel) > skillMaxPathBytes {
		return fmt.Errorf("%q is longer than %d bytes", rel, skillMaxPathBytes)
	}
	segments := strings.Split(rel, "/")
	if len(segments) > skillMaxDepth {
		return fmt.Errorf("%q is nested more than %d folders deep", rel, skillMaxDepth)
	}
	for _, s := range segments {
		if !skillPathSegment.MatchString(s) {
			return fmt.Errorf("%q holds a character outside letters, digits, spaces and . _ + @ = , ~ -, "+
				"or begins or ends a name with a space", rel)
		}
		if strings.HasPrefix(strings.ToLower(s), ".ferentin") {
			return fmt.Errorf("%q: names beginning .ferentin are kept for the endpoint agent", rel)
		}
	}
	return nil
}

// skillDigest is the endpoint's artifact digest v1 for a skill (endpoint ADR
// 0030): SHA-256 over a domain prefix and one record per file and folder,
// sorted by the bytes of its path. It has to match the platform's
// (ManagedSkillTree.canonicalHash), which returns it as contentSha256.
func skillDigest(files []skillFile) (string, error) {
	entries := map[string]*skillFile{} // nil value = folder
	folded := map[string]string{}
	add := func(p string, f *skillFile) error {
		key := strings.ToLower(p)
		if clash, ok := folded[key]; ok && clash != p {
			return fmt.Errorf("%q and %q differ only in case, which a Mac cannot hold side by side", clash, p)
		}
		folded[key] = p
		entries[p] = f
		return nil
	}
	for i := range files {
		p := files[i].path
		if err := add(p, &files[i]); err != nil {
			return "", err
		}
		for j, c := range p {
			if c == '/' {
				if err := add(p[:j], nil); err != nil {
					return "", err
				}
			}
		}
	}
	if len(entries) > skillMaxEntries {
		return "", fmt.Errorf("the skill has more than %d files and folders", skillMaxEntries)
	}
	paths := make([]string, 0, len(entries))
	for p, f := range entries {
		stored := p
		if f == nil {
			stored += "/"
		}
		if !fitsArchive(stored) {
			return "", fmt.Errorf("%q is too long to store: its last part may be at most %d bytes and the "+
				"folders above it at most %d", p, skillMaxNameBytes, skillMaxPrefixBytes)
		}
		paths = append(paths, p)
	}
	sort.Strings(paths)

	h := sha256.New()
	h.Write([]byte("ferentin-artifact-digest/v1\x00skill\x00"))
	for _, p := range paths {
		h.Write([]byte(p))
		h.Write([]byte{0})
		f := entries[p]
		if f == nil {
			h.Write([]byte{2})
			continue
		}
		exec := byte(0)
		if f.executable {
			exec = 1
		}
		h.Write([]byte{1, exec})
		sum := sha256.Sum256(f.content)
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// skillNameFrom reads `name` from SKILL.md's YAML frontmatter.
func skillNameFrom(skillMd []byte) (string, error) {
	text := strings.ReplaceAll(string(bytes.TrimPrefix(skillMd, []byte("\xef\xbb\xbf"))), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", errors.New("SKILL.md does not start with YAML frontmatter (a line holding only ---)")
	}
	front, _, ok := strings.Cut(rest+"\n", "\n---\n")
	if !ok {
		return "", errors.New("SKILL.md's frontmatter is not closed (no second line holding only ---)")
	}
	var meta struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		return "", fmt.Errorf("SKILL.md's frontmatter is not valid YAML: %w", err)
	}
	if len(meta.Name) > 64 || !skillNamePattern.MatchString(meta.Name) {
		return "", fmt.Errorf("SKILL.md's frontmatter name %q must be 1 to 64 lower-case letters and digits, "+
			"in words separated by single hyphens", meta.Name)
	}
	return meta.Name, nil
}

// paths lists the files, sorted, for the plan to show.
func (t *skillTree) paths() []string {
	out := make([]string, 0, len(t.files))
	for _, f := range t.files {
		out = append(out, f.path)
	}
	sort.Strings(out)
	return out
}

func (t *skillTree) uploadFiles() *[]adminapi.ManagedSkillUploadFile {
	out := make([]adminapi.ManagedSkillUploadFile, 0, len(t.files))
	for _, f := range t.files {
		p, exec, content := f.path, f.executable, base64.StdEncoding.EncodeToString(f.content)
		out = append(out, adminapi.ManagedSkillUploadFile{Path: &p, Executable: &exec, ContentBase64: &content})
	}
	return &out
}
