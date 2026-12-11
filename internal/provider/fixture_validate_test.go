package provider

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Validate every acceptance-test fixture against the real provider schema,
// with no platform and no credentials.
//
// This is the gate issue #6 was missing. Four of the seven failures it lists —
// `tags` not being an attribute, `endpoint` missing from the MCP server
// fixture, a `transport` value outside the enum, an un-`jsonencode`d criteria
// value — are schema drift that `terraform validate` catches on its own,
// because validate runs the provider's schema and ValidateConfig locally. They
// sat red for as long as they did only because the sole way to exercise a
// fixture was a full apply against local dev, which needs credentials nobody
// has in CI.
//
// What this does NOT cover: anything the platform decides (uniqueness, FK
// integrity, scope checks). Those still need `make testacc-local`.
func TestAcceptanceFixturesValidate(t *testing.T) {
	tfBin, cliConfig := devOverrideCLI(t)

	// The fixtures embed providerBlock(); swap it for one that also declares
	// required_providers, which a standalone `terraform validate` needs and the
	// in-process acctest harness supplies itself.
	const versions = `
terraform {
  required_providers {
    ferentin = {
      source = "ferentin-net/ferentin"
    }
  }
}

provider "ferentin" {}
`

	fixtures := map[string]string{
		"edge_site":            configEdgeSite("tf-acc-fixture", "Fixture site", "primary"),
		"llm_provider":         configLLMProvider("tf-acc-fixture", "test-key", 1),
		"mcp_server":           configMCPServer("tf-acc-fixture"),
		"mcp_server_from_card": configMCPServerFromCard("tf-acc-fixture", 100),
		"otel_sink":            configOtelSink("tf-acc-fixture"),
		"mcp_provider":         configMCPProvider("tf-acc-fixture", "Fixture provider"),
		"mcp_policy":           configMCPPolicy("tf-acc-fixture", "allow", 60),
		"llm_policy":           configLLMPolicy("tf-acc-fixture", "AND"),
		"otel_policy":          configOtelPolicy("tf-acc-fixture", "tf-acc-fixture-sink", `["traces", "logs"]`),
		"ai_agent":             configAIAgent("tf-acc-fixture"),
		"data_protection":      configDataProtectionPolicy("tf-acc-fixture", "redact", "blocked"),
		"device_group":         configDeviceGroup("tf-acc-fixture", "Fixture group", "manual"),
		"endpoint_rule":        configEndpointRule("fixture", 10, "block", ""),
		"endpoint_rule_hard":   configEndpointRule("fixture", 20, "steer", "https://edge.example.com/v1"),
		"endpoint_criteria": configEndpointRuleWithCriteria("fixture", `
  criteria_combinator = "AND"
  criteria = [{
    operator = "AND"
    conditions = [{
      field    = "department"
      operator = "equals"
      value    = jsonencode("legal")
    }]
  }]
`),
	}

	for name, cfg := range fixtures {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			body := versions + strings.TrimPrefix(cfg, providerBlock())
			if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(body), 0o600); err != nil {
				t.Fatalf("write fixture: %v", err)
			}

			if out, err := cliValidate(tfBin, cliConfig, dir); err != nil {
				t.Errorf("%s validate failed for the %s fixture: %v\n%s\n--- config ---\n%s",
					filepath.Base(tfBin), name, err, out, body)
			}
		})
	}
}

// mirrorVersion is the version the provider under test is offered at in the
// filesystem mirror devOverrideCLI writes. It has to satisfy every
// example's constraint (all are "~> 0.1" today), so it sits high in 0.x.
const mirrorVersion = "0.99.0"

// devOverrideCLI builds the provider once and writes a dev_overrides CLI
// config pointing at it, so validate resolves the binary under test instead of
// the registry. FERENTIN_TEST_CLI selects terraform (default) or tofu. An explicit
// selection must be installed; local runs skip when the default CLI is absent.
//
// The same binary is also offered from a filesystem mirror, and the registry is
// told never to supply the provider. `terraform init` only runs for an example
// that needs another provider (hashicorp/google). Terraform 1.11, the floor CI
// tests, still looks up a dev-overridden provider during init (1.15 does not),
// and from the registry that lookup fails: the provider is not published
// there. The mirror answers it locally. validate always uses the dev override.
func devOverrideCLI(t *testing.T) (tfBin, cliConfig string) {
	t.Helper()
	cli := os.Getenv("FERENTIN_TEST_CLI")
	explicit := cli != ""
	if !explicit {
		cli = "terraform"
	}
	registryHost := "registry.terraform.io"
	switch cli {
	case "terraform":
	case "tofu":
		registryHost = "registry.opentofu.org"
	default:
		t.Fatalf("FERENTIN_TEST_CLI must be terraform or tofu, got %q", cli)
	}
	tfBin, err := exec.LookPath(cli)
	if err != nil {
		if explicit {
			t.Fatalf("selected CLI %s not on PATH: %v", cli, err)
		}
		t.Skip("terraform not on PATH; skipping validation")
	}

	binDir := t.TempDir()
	binPath := filepath.Join(binDir, "terraform-provider-ferentin")
	build := exec.Command("go", "build", "-o", binPath, "../..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build provider: %v\n%s", err, out)
	}

	// The unpacked mirror layout: HOST/NAMESPACE/TYPE/VERSION/OS_ARCH/binary.
	mirrorDir := t.TempDir()
	platformDir := filepath.Join(mirrorDir, registryHost, "ferentin-net", "ferentin",
		mirrorVersion, runtime.GOOS+"_"+runtime.GOARCH)
	if err := os.MkdirAll(platformDir, 0o755); err != nil {
		t.Fatalf("create provider mirror: %v", err)
	}
	bin, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read provider binary: %v", err)
	}
	mirrored := filepath.Join(platformDir, "terraform-provider-ferentin_v"+mirrorVersion)
	if err := os.WriteFile(mirrored, bin, 0o755); err != nil { //nolint:gosec // an executable has to be executable
		t.Fatalf("write provider mirror: %v", err)
	}

	cliConfig = filepath.Join(t.TempDir(), "dev.tfrc")
	if err := os.WriteFile(cliConfig, []byte(`provider_installation {
  dev_overrides { "`+registryHost+`/ferentin-net/ferentin" = "`+binDir+`" }
  filesystem_mirror {
    path    = "`+mirrorDir+`"
    include = ["`+registryHost+`/ferentin-net/ferentin"]
  }
  direct {
    exclude = ["`+registryHost+`/ferentin-net/ferentin"]
  }
}
`), 0o600); err != nil {
		t.Fatalf("write CLI config: %v", err)
	}
	return tfBin, cliConfig
}

func cliValidate(tfBin, cliConfig, dir string) ([]byte, error) {
	cmd := exec.Command(tfBin, "validate", "-no-color")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+cliConfig)
	return cmd.CombinedOutput()
}
