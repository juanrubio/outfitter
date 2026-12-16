package catalog

import (
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func TestDefaultCatalogHasNoUbiTools(t *testing.T) {
	t.Parallel()
	cat, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range cat.Tools {
		if tool.Backend == domain.BackendMiseUbi || strings.Contains(tool.InstallCmd, "ubi:") {
			t.Errorf("tool %q still uses ubi: %s", tool.ID, tool.InstallCmd)
		}
	}
}

func TestUbiAliasIsRewrittenToGitHub(t *testing.T) {
	t.Parallel()
	tool := rewriteUbi(domain.Tool{
		Backend:    domain.BackendMiseUbi,
		Package:    "ubi:owner/repo",
		InstallCmd: "mise use --global ubi:owner/repo[exe=x]@latest",
	})
	if tool.Backend != domain.BackendMiseGitHub || tool.Package != "owner/repo" ||
		tool.InstallCmd != "mise use --global github:owner/repo[bin=x]@latest" {
		t.Fatalf("got %+v", tool)
	}
}
