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

func TestPlanShowsTheLegacyEntryItRemoves(t *testing.T) {
	t.Parallel()
	tool := Tool{ID: "wacli", Binary: "wacli", Backend: BackendMiseGitHub, Package: "steipete/wacli"}
	plan := BuildActionPlan(
		[]Tool{tool},
		map[string]ToolState{"wacli": {
			InstalledVersion: "0.2.0", Provenance: ProvenanceMise, LegacySpec: "ubi:steipete/wacli",
		}},
		map[string]DesiredAction{"wacli": ActionRemove},
		true,
		"",
	)
	want := "mise unuse --global ubi:steipete/wacli && mise prune --tools --yes ubi:steipete/wacli" +
		" && mise unuse --global github:steipete/wacli && mise prune --tools --yes github:steipete/wacli"
	if got := plan.Removals[0].Command; got != want {
		t.Fatalf("command = %q\n   want %q", got, want)
	}
}
