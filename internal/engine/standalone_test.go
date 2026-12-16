package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func TestStandaloneOMPBinaryCanBeAdopted(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	binary := filepath.Join(home, ".local", "bin", "omp")
	writeTestFile(t, binary, "release binary", 0o755)
	inspector := &Inspector{
		HomeDir:  home,
		LookPath: lookPathFromMap(map[string]string{"omp": binary}),
		Getenv:   func(string) string { return "" },
		Runner: &fakeRunner{respond: func(_ context.Context, _ string, _ ...string) ([]byte, error) {
			return []byte("omp/19.4.3"), nil
		}},
	}
	cat := testCatalog(testTool("omp", "omp", domain.BackendMiseGitHub, "can1357/oh-my-pi"))

	states := inspector.InspectLocal(context.Background(), cat)
	state := states["omp"]

	if state.Provenance != domain.ProvenanceExternal || state.InstalledVersion != "19.4.3" {
		t.Fatalf("provenance=%q version=%q", state.Provenance, state.InstalledVersion)
	}
	plan := domain.BuildActionPlan(cat.Tools, states,
		map[string]domain.DesiredAction{"omp": domain.ActionUpdate}, true, "")
	step := plan.Updates[0]
	if step.Blocked != "" || !step.Migrate || step.StrayBinaryPath != binary {
		t.Fatalf("step = %+v, want adoption with the old binary reported", step)
	}
}
