package provider

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// examplesVersions is added to an example directory that declares no
// required_providers of its own. The per-resource and per-data-source examples
// are snippets tfplugindocs embeds in the docs, so they carry no terraform
// block, and a standalone `terraform validate` cannot resolve the provider
// without one.
const examplesVersions = `terraform {
  required_providers {
    ferentin = {
      source = "ferentin-net/ferentin"
    }
  }
}
`

// Validate every directory under examples/ against the real provider schema.
//
// These are the configurations the registry docs show and the scenario
// examples people copy, and before this nothing checked that they still
// validated: CHANGELOG records examples that used a strategy that does not
// exist and enum values in the wrong case. terraform fmt -check covered only
// their formatting.
//
// Each example is copied into a temp directory first, so a snippet can be
// given the terraform block it lacks without touching the committed file.
func TestExamplesValidate(t *testing.T) {
	tfBin, cliConfig := devOverrideCLI(t)
	pluginCache := t.TempDir()

	dirs := exampleDirs(t, filepath.Join("..", "..", "examples"))
	if len(dirs) == 0 {
		t.Fatal("found no example directories; the walk is looking in the wrong place")
	}

	for _, src := range dirs {
		name := filepath.ToSlash(strings.TrimPrefix(src, filepath.Join("..", "..")+string(filepath.Separator)))
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			declaresProviders := copyExample(t, src, dir)
			if !declaresProviders {
				if err := os.WriteFile(filepath.Join(dir, "versions.tf"), []byte(examplesVersions), 0o600); err != nil {
					t.Fatalf("write versions.tf: %v", err)
				}
			}
			// An example that also uses another provider (the Google Cloud half
			// of google-drive-keyless) needs it installed first; the Ferentin
			// provider is a dev override and needs no init, though Terraform
			// 1.11 looks it up anyway (devOverrideCLI's mirror answers).
			// This is the one step here that reaches the registry.
			if others := otherProviders(t, dir); len(others) > 0 {
				init := exec.Command(tfBin, "init", "-backend=false", "-input=false", "-no-color")
				init.Dir = dir
				init.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+cliConfig, "TF_PLUGIN_CACHE_DIR="+pluginCache)
				if out, err := init.CombinedOutput(); err != nil {
					t.Fatalf("%s init for %s (needs %v): %v\n%s", filepath.Base(tfBin), name, others, err, out)
				}
			}
			if out, err := cliValidate(tfBin, cliConfig, dir); err != nil {
				t.Errorf("%s validate failed for %s: %v\n%s", filepath.Base(tfBin), name, err, out)
			}
		})
	}
}

// providerSource matches a required_providers `source = "..."` line: a
// provider address, [HOST/]NAMESPACE/TYPE. Resource arguments are named
// `source` too (a device group's `source = "manual"`, an endpoint rule's), and
// matching those sent ten examples through a `terraform init` they did not
// need. A provider address always has a slash; those values never do.
var providerSource = regexp.MustCompile(`(?m)^\s*source\s*=\s*"((?:[A-Za-z0-9.-]+/)?[A-Za-z0-9-]+/[A-Za-z0-9-]+)"`)

// otherProviders lists the provider sources an example declares besides the
// Ferentin provider.
func otherProviders(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		t.Fatalf("glob %s: %v", dir, err)
	}
	var others []string
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for _, m := range providerSource.FindAllStringSubmatch(string(data), -1) {
			if strings.TrimPrefix(m[1], "registry.terraform.io/") != "ferentin-net/ferentin" {
				others = append(others, m[1])
			}
		}
	}
	return others
}

// exampleDirs returns every directory under root that holds a .tf file.
func exampleDirs(t *testing.T, root string) []string {
	t.Helper()
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".tf") {
			seen[filepath.Dir(path)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	dirs := make([]string, 0, len(seen))
	for d := range seen {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return dirs
}

// copyExample copies src (recursively, so a file() reference into a
// subdirectory still resolves) into dst and reports whether any .tf file in it
// declares required_providers.
func copyExample(t *testing.T, src, dst string) (declaresProviders bool) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		// Skip anything a local `terraform init` or apply left behind.
		if strings.HasPrefix(rel, ".terraform") || strings.HasSuffix(rel, ".tfstate") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".tf") && strings.Contains(string(data), "required_providers") {
			declaresProviders = true
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copy %s: %v", src, err)
	}
	return declaresProviders
}
