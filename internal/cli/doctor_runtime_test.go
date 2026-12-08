package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/catalog"
	"github.com/juanrubio/outfitter/internal/domain"
	"github.com/juanrubio/outfitter/internal/engine"
)

func miseRuntime(installed string) domain.ToolState {
	return domain.ToolState{
		InstalledVersion: installed,
		BinaryPath:       "/home/u/.local/share/mise/shims/x",
		Provenance:       domain.ProvenanceMise,
		CheckStatus:      domain.StatusUnknown,
	}
}

// runtimeDeps returns shell-unintegrated deps whose local inspection reports
// the given node and uv states, and records which tools doctor inspected.
func runtimeDeps(t *testing.T, node, uv domain.ToolState) (Deps, *[]string) {
	t.Helper()
	deps := unintegratedShellDeps(t)
	base := deps.InspectLocal
	var inspected []string
	deps.InspectLocal = func(ctx context.Context, cat *catalog.Catalog) map[string]domain.ToolState {
		inspected = inspected[:0]
		for _, tool := range cat.Tools {
			inspected = append(inspected, tool.ID)
		}
		states := base(ctx, cat)
		states["node"] = node
		states["uv"] = uv
		return states
	}
	return deps, &inspected
}

func writeLatestCache(t *testing.T, deps Deps, latest map[string]string) {
	t.Helper()
	states := make(map[string]domain.ToolState, len(latest))
	for id, version := range latest {
		states[id] = domain.ToolState{LatestVersion: version, CheckStatus: domain.StatusReady}
	}
	path := engine.DefaultCachePath(deps.HomeDir)
	if err := engine.SaveCache(path, engine.CacheSnapshot{States: states}); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorReportsOutdatedRuntimes(t *testing.T) {
	deps, inspected := runtimeDeps(t, miseRuntime("24.22.0"), miseRuntime("0.13.7"))
	writeLatestCache(t, deps, map[string]string{"node": "24.23.0", "uv": "0.13.13"})
	out, err := runCLI(t, deps, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Runtimes:", "Node.js", "24.22.0 → 24.23.0", "0.13.7 → 0.13.13", "Fix: outfitter update node uv"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing %q:\n%s", want, out)
		}
	}
	if got := strings.Join(*inspected, ","); got != "node,uv" {
		t.Errorf("doctor inspected %q, want only the runtimes", got)
	}
}

func TestDoctorJSONIncludesRuntimes(t *testing.T) {
	deps, _ := runtimeDeps(t, miseRuntime("24.22.0"), miseRuntime("0.13.13"))
	writeLatestCache(t, deps, map[string]string{"node": "24.23.0", "uv": "0.13.13"})
	out, err := runCLI(t, deps, "doctor", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Runtimes []struct {
			ID               string `json:"id"`
			InstalledVersion string `json:"installed_version"`
			LatestVersion    string `json:"latest_version"`
			Outdated         bool   `json:"outdated"`
			Managed          bool   `json:"managed"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("doctor JSON invalid: %v\n%s", err, out)
	}
	if len(report.Runtimes) != 2 {
		t.Fatalf("runtimes = %+v, want node and uv", report.Runtimes)
	}
	node, uv := report.Runtimes[0], report.Runtimes[1]
	if node.ID != "node" || node.InstalledVersion != "24.22.0" || node.LatestVersion != "24.23.0" || !node.Outdated || !node.Managed {
		t.Errorf("node = %+v", node)
	}
	if uv.ID != "uv" || uv.Outdated || !uv.Managed {
		t.Errorf("uv = %+v, want current and managed", uv)
	}
}

func TestDoctorRuntimesWithoutCache(t *testing.T) {
	deps, _ := runtimeDeps(t, miseRuntime("24.22.0"), miseRuntime("0.13.13"))
	deps.InspectUpstream = func(context.Context, *catalog.Catalog, map[string]domain.ToolState, func(string, domain.ToolState)) map[string]domain.ToolState {
		t.Error("doctor must not query upstream registries")
		return nil
	}
	out, err := runCLI(t, deps, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "latest unknown") || !strings.Contains(out, "outfitter check") {
		t.Errorf("doctor should explain the missing latest version:\n%s", out)
	}
	if strings.Contains(out, "Fix:") {
		t.Errorf("doctor offered a fix without knowing a newer version:\n%s", out)
	}
}

func TestDoctorRuntimesReportedWhenIntegrated(t *testing.T) {
	deps, _ := runtimeDeps(t, miseRuntime("24.22.0"), miseRuntime("0.13.13"))
	writeLatestCache(t, deps, map[string]string{"node": "24.23.0", "uv": "0.13.13"})
	if _, err := runCLI(t, deps, "doctor", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, deps, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Shell integration OK") || !strings.Contains(out, "24.22.0 → 24.23.0") {
		t.Errorf("integrated doctor must still report runtimes:\n%s", out)
	}
}

func TestDoctorUnmanagedRuntime(t *testing.T) {
	nvm := domain.ToolState{
		InstalledVersion: "20.1.0",
		BinaryPath:       "/home/u/.nvm/versions/node/v20.1.0/bin/node",
		Provenance:       domain.ProvenanceExternal,
	}
	deps, _ := runtimeDeps(t, nvm, miseRuntime("0.13.13"))
	writeLatestCache(t, deps, map[string]string{"node": "24.23.0", "uv": "0.13.13"})
	out, err := runCLI(t, deps, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "not managed by mise") {
		t.Errorf("external Node should be reported as unmanaged:\n%s", out)
	}
	if strings.Contains(out, "Fix:") {
		t.Errorf("doctor offered a mise fix for an unmanaged Node:\n%s", out)
	}
}

func TestDoctorFixStillOnlyTouchesRC(t *testing.T) {
	deps, _ := runtimeDeps(t, miseRuntime("24.22.0"), miseRuntime("0.13.7"))
	writeLatestCache(t, deps, map[string]string{"node": "24.23.0", "uv": "0.13.13"})
	deps.RunPlan = func(context.Context, domain.ActionPlan, func(engine.StepEvent)) engine.PlanResult {
		t.Error("doctor --fix must not execute a plan")
		return engine.PlanResult{}
	}
	if _, err := runCLI(t, deps, "doctor", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorDemoShowsOutdatedRuntime(t *testing.T) {
	deps, _ := testDeps(t)
	out, err := runCLI(t, deps, "--demo", "doctor")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "24.22.0 → 24.23.0") {
		t.Errorf("demo doctor missing the fictional outdated runtime:\n%s", out)
	}
	out, err = runCLI(t, deps, "--demo", "doctor", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"runtimes"`) || !strings.Contains(out, `"outdated": true`) {
		t.Errorf("demo doctor JSON missing runtimes:\n%s", out)
	}
}
