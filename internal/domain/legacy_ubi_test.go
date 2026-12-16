package domain

import "testing"

func TestPlanShowsTheLegacyPinItInstalls(t *testing.T) {
	t.Parallel()
	tool := Tool{ID: "wacli", Binary: "wacli", Backend: BackendMiseGitHub, Package: "steipete/wacli"}
	tool.InstallCmd = DefaultInstallCommand(tool)
	plan := BuildActionPlan(
		[]Tool{tool},
		map[string]ToolState{"wacli": {
			InstalledVersion: "0.2.0", LatestVersion: "0.28.0", Provenance: ProvenanceMise,
			LegacySpec: "ubi:steipete/wacli", LegacyRequest: "0.2.0",
		}},
		map[string]DesiredAction{"wacli": ActionUpdate},
		true,
		"",
	)
	step := plan.Updates[0]
	want := "mise use --global github:steipete/wacli@0.2.0 && mise unuse --global ubi:steipete/wacli"
	if step.Command != want || step.ToVersion != "0.2.0" {
		t.Fatalf("command=%q to=%q", step.Command, step.ToVersion)
	}
}
