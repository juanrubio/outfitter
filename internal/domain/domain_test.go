package domain_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func TestBackendTypeValidation(t *testing.T) {
	valid := []domain.BackendType{
		domain.BackendMiseAqua,
		domain.BackendMiseUbi,
		domain.BackendMiseGitHub,
		domain.BackendMiseNPM,
		domain.BackendUV,
		domain.BackendAPT,
		domain.BackendVendor,
		domain.BackendSource,
	}
	for _, backend := range valid {
		if !backend.IsValid() {
			t.Errorf("%q should be valid", backend)
		}
	}
	for _, backend := range []domain.BackendType{"", "mise", "pipx", "npm"} {
		if backend.IsValid() {
			t.Errorf("%q should be invalid", backend)
		}
	}

	requiresMise := map[domain.BackendType]bool{
		domain.BackendMiseAqua:   true,
		domain.BackendMiseUbi:    true,
		domain.BackendMiseGitHub: true,
		domain.BackendMiseNPM:    true,
		domain.BackendUV:         true,
		domain.BackendAPT:        false,
		domain.BackendVendor:     false,
		domain.BackendSource:     false,
	}
	for backend, want := range requiresMise {
		if got := backend.RequiresMise(); got != want {
			t.Errorf("%q RequiresMise() = %v, want %v", backend, got, want)
		}
	}
}

func TestNextAction(t *testing.T) {
	tests := []struct {
		name      string
		current   domain.DesiredAction
		installed bool
		outdated  bool
		want      domain.DesiredAction
	}{
		{"not installed empty", "", false, false, domain.ActionInstall},
		{"not installed none", domain.ActionNone, false, false, domain.ActionInstall},
		{"not installed install", domain.ActionInstall, false, false, domain.ActionNone},
		{"not installed remove", domain.ActionRemove, false, false, domain.ActionInstall},
		{"not installed update", domain.ActionUpdate, false, false, domain.ActionNone},

		{"outdated empty", "", true, true, domain.ActionUpdate},
		{"outdated none", domain.ActionNone, true, true, domain.ActionUpdate},
		{"outdated update", domain.ActionUpdate, true, true, domain.ActionRemove},
		{"outdated remove", domain.ActionRemove, true, true, domain.ActionNone},
		{"outdated install", domain.ActionInstall, true, true, domain.ActionUpdate},

		{"current empty", "", true, false, domain.ActionRemove},
		{"current none", domain.ActionNone, true, false, domain.ActionRemove},
		{"current install", domain.ActionInstall, true, false, domain.ActionRemove},
		{"current update", domain.ActionUpdate, true, false, domain.ActionRemove},
		{"current remove", domain.ActionRemove, true, false, domain.ActionNone},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := domain.NextAction(test.current, test.installed, test.outdated)
			if got != test.want {
				t.Fatalf("NextAction(%q, %v, %v) = %q, want %q", test.current, test.installed, test.outdated, got, test.want)
			}
		})
	}
}

func TestMarker(t *testing.T) {
	tests := []struct {
		name      string
		action    domain.DesiredAction
		installed bool
		outdated  bool
		mark      string
		token     string
		label     string
	}{
		{"install queued", domain.ActionInstall, false, false, "[+]", "accent", "Install queued"},
		{"update queued", domain.ActionUpdate, true, true, "[↑]", "accent", "Update queued"},
		{"remove queued", domain.ActionRemove, true, false, "[-]", "error", "Remove queued"},
		{"outdated", domain.ActionNone, true, true, "[!]", "low", "Update available"},
		{"current", domain.ActionNone, true, false, "[✓]", "good", "Installed (current)"},
		{"missing", domain.ActionNone, false, false, "[ ]", "muted", "Not installed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mark, token, label := domain.Marker(test.action, test.installed, test.outdated)
			if mark != test.mark || token != test.token || label != test.label {
				t.Fatalf("Marker() = (%q, %q, %q), want (%q, %q, %q)",
					mark, token, label, test.mark, test.token, test.label)
			}
		})
	}
}

func TestToolState(t *testing.T) {
	missing := domain.ToolState{LatestVersion: "1.0.0"}
	if missing.IsInstalled() {
		t.Fatal("missing tool should not be installed")
	}
	if missing.IsOutdated() {
		t.Fatal("missing tool should not be outdated")
	}

	current := domain.ToolState{InstalledVersion: "1.0.0", LatestVersion: "1.0.0"}
	if !current.IsInstalled() {
		t.Fatal("current tool should be installed")
	}
	if current.IsOutdated() {
		t.Fatal("current tool should not be outdated")
	}

	outdated := domain.ToolState{InstalledVersion: "1.0.0", LatestVersion: "1.1.0"}
	if !outdated.IsOutdated() {
		t.Fatal("older tool should be outdated")
	}

	unknownLatest := domain.ToolState{InstalledVersion: "1.0.0"}
	if unknownLatest.IsOutdated() {
		t.Fatal("tool with unknown latest version should not be outdated")
	}

	newerInstalled := domain.ToolState{InstalledVersion: "2.0.23", LatestVersion: "1.19.3"}
	if newerInstalled.IsOutdated() {
		t.Fatal("newer installed version (e.g. OpenCode v2 vs v1 release tag) should not be marked outdated")
	}

	nonNumericLatest := domain.ToolState{InstalledVersion: "1.8.1", LatestVersion: "jq"}
	if nonNumericLatest.IsOutdated() {
		t.Fatal("non-numeric latest version should not be marked outdated")
	}

	if got := domain.CompareVersions("2.0.23", "1.19.3"); got <= 0 {
		t.Fatalf("CompareVersions(2.0.23, 1.19.3) = %d, want > 0", got)
	}
	if got := domain.CompareVersions("1.4.12-R6501.0", "1.4.10-R6427.1"); got <= 0 {
		t.Fatalf("CompareVersions(1.4.12-R6501.0, 1.4.10-R6427.1) = %d, want > 0", got)
	}
}

// TestOwnedShadowIsNeverOfferedForRemoval covers a copy that belongs to
// another manager: it is reported, but no surface may offer to delete it.
func TestOwnedShadowIsNeverOfferedForRemoval(t *testing.T) {
	omp := domain.Tool{ID: "omp", Binary: "omp", Backend: domain.BackendMiseGitHub, GlobalOnly: true}
	owned := domain.ToolState{
		ShadowedBy:     "/home/u/.nvm/versions/node/v20/bin/omp",
		ShadowOwner:    domain.OwnerNPM,
		RemovalCommand: "/home/u/.nvm/versions/node/v20/bin/npm uninstall -g omp",
	}
	if owned.ShadowRemovable(omp) {
		t.Error("ShadowRemovable() = true for a copy npm owns")
	}
	if got := owned.ShadowRemovalCommand(omp); got != "" {
		t.Errorf("ShadowRemovalCommand() = %q, want none", got)
	}
	if got, want := owned.ShadowAdvice(omp), "owned by npm, so Outfitter won't remove it"; got != want {
		t.Errorf("ShadowAdvice() = %q, want %q", got, want)
	}

	standalone := domain.ToolState{ShadowedBy: "/home/u/.local/bin/omp", ShadowOwner: domain.OwnerStandalone}
	if !standalone.ShadowRemovable(omp) {
		t.Error("ShadowRemovable() = false for a standalone copy")
	}
	if got, want := standalone.ShadowAdvice(omp), "remove: $ rm /home/u/.local/bin/omp"; got != want {
		t.Errorf("ShadowAdvice() = %q, want %q", got, want)
	}
	if (domain.ToolState{ShadowedBy: "/home/u/.local/bin/omp"}).ShadowRemovable(omp) {
		t.Error("ShadowRemovable() = true for a copy whose owner was never looked up")
	}
	if (domain.ToolState{ShadowOwner: domain.OwnerStandalone}).ShadowRemovable(omp) {
		t.Error("ShadowRemovable() = true without a shadow")
	}
}

func TestShadowRemovalCommand(t *testing.T) {
	tests := []struct {
		name       string
		shadowedBy string
		want       string
	}{
		{"system path needs sudo", "/usr/local/bin/dust", "sudo rm /usr/local/bin/dust"},
		{"home path needs no sudo", "/home/u/.local/bin/dust", "rm /home/u/.local/bin/dust"},
		{"empty", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			state := domain.ToolState{ShadowedBy: test.shadowedBy, ShadowOwner: domain.OwnerStandalone}
			dust := domain.Tool{ID: "dust", Binary: "dust", Backend: domain.BackendMiseAqua}
			if got := state.ShadowRemovalCommand(dust); got != test.want {
				t.Fatalf("ShadowRemovalCommand() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestDefaultCommands(t *testing.T) {
	tests := []struct {
		name    string
		tool    domain.Tool
		install string
		update  string
		remove  string
	}{
		{
			name:    "aqua",
			tool:    domain.Tool{Backend: domain.BackendMiseAqua, Package: "jesseduffield/lazygit", Binary: "lazygit"},
			install: "mise use --global aqua:jesseduffield/lazygit@latest",
			update:  "mise upgrade aqua:jesseduffield/lazygit",
			remove:  "mise unuse --global aqua:jesseduffield/lazygit && mise prune --tools --yes aqua:jesseduffield/lazygit",
		},
		{
			name:    "ubi already prefixed",
			tool:    domain.Tool{Backend: domain.BackendMiseUbi, Package: "ubi:juanrubio/boardwalk", Binary: "boardwalk"},
			install: "mise use --global ubi:juanrubio/boardwalk@latest",
			update:  "mise upgrade ubi:juanrubio/boardwalk",
			remove:  "mise unuse --global ubi:juanrubio/boardwalk && mise prune --tools --yes ubi:juanrubio/boardwalk",
		},
		{
			name:    "npm",
			tool:    domain.Tool{Backend: domain.BackendMiseNPM, Package: "@openai/codex", Binary: "codex"},
			install: "mise use --global npm:@openai/codex@latest",
			update:  "mise upgrade npm:@openai/codex",
			remove:  "mise unuse --global npm:@openai/codex && mise prune --tools --yes npm:@openai/codex",
		},
		{
			name:    "uv",
			tool:    domain.Tool{Backend: domain.BackendUV, Package: "browser-use", Binary: "browser-use"},
			install: "mise x uv -- uv tool install browser-use",
			update:  "mise x uv -- uv tool upgrade browser-use",
			remove:  "mise x uv -- uv tool uninstall browser-use",
		},
		{
			name:    "apt",
			tool:    domain.Tool{Backend: domain.BackendAPT, Package: "tmux", Binary: "tmux"},
			install: "sudo apt-get install -y tmux",
			update:  "sudo apt-get install --only-upgrade -y tmux",
			remove:  "sudo apt-get remove -y tmux",
		},
		{
			name:    "source",
			tool:    domain.Tool{Backend: domain.BackendSource, Binary: "quotary", SourceDir: "~/repos/quotary"},
			install: "go -C ~/repos/quotary build -o ~/.local/bin/quotary ./cmd/quotary",
			update:  "go -C ~/repos/quotary build -o ~/.local/bin/quotary ./cmd/quotary",
			remove:  "rm -f ~/.local/bin/quotary",
		},
		{
			name:    "source build override",
			tool:    domain.Tool{Backend: domain.BackendSource, Binary: "quotary", BuildCmd: "go build -o out/quotary ./cmd/quotary"},
			install: "go build -o out/quotary ./cmd/quotary",
			update:  "go build -o out/quotary ./cmd/quotary",
			remove:  "rm -f ~/.local/bin/quotary",
		},
		{
			name:    "vendor without explicit commands",
			tool:    domain.Tool{Backend: domain.BackendVendor, Package: "vendor/tool", Binary: "tool"},
			install: "",
			update:  "",
			remove:  "",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.tool.InstallCommand(); got != test.install {
				t.Errorf("InstallCommand() = %q, want %q", got, test.install)
			}
			if got := test.tool.UpdateCommand(); got != test.update {
				t.Errorf("UpdateCommand() = %q, want %q", got, test.update)
			}
			if got := test.tool.RemoveCommand(); got != test.remove {
				t.Errorf("RemoveCommand() = %q, want %q", got, test.remove)
			}
		})
	}
}

func TestExplicitCommandsWin(t *testing.T) {
	tool := domain.Tool{
		Backend:    domain.BackendAPT,
		Package:    "tmux",
		Binary:     "tmux",
		InstallCmd: "custom install",
		UpdateCmd:  "custom update",
		RemoveCmd:  "custom remove",
	}
	if got := tool.CommandFor(domain.ActionInstall); got != "custom install" {
		t.Fatalf("install command = %q", got)
	}
	if got := tool.CommandFor(domain.ActionUpdate); got != "custom update" {
		t.Fatalf("update command = %q", got)
	}
	if got := tool.CommandFor(domain.ActionRemove); got != "custom remove" {
		t.Fatalf("remove command = %q", got)
	}
	if got := tool.CommandFor(domain.ActionNone); got != "" {
		t.Fatalf("none command = %q", got)
	}
}

// TestMiseRemoveShowsWhatRuns covers catalogs exported by older versions: their
// remove_cmd lacks the second command, and the adapter runs both anyway.
func TestMiseRemoveShowsWhatRuns(t *testing.T) {
	tool := domain.Tool{
		Backend: domain.BackendMiseGitHub, Package: "owner/synth[bin=synth]", Binary: "synth",
		RemoveCmd: "mise unuse --global 'github:owner/synth[bin=synth]'",
	}
	want := "mise unuse --global 'github:owner/synth[bin=synth]' && mise prune --tools --yes 'github:owner/synth[bin=synth]'"
	if got := tool.RemoveCommand(); got != want {
		t.Fatalf("remove command = %q, want %q", got, want)
	}
}

// TestRuntimeRemoveKeepsOtherVersions guards versions of Node that the user
// installed for something else, with the packages that npm put in them.
func TestRuntimeRemoveKeepsOtherVersions(t *testing.T) {
	node := domain.Tool{ID: "node", Binary: "node", Backend: domain.BackendMiseGitHub, Package: "node", Runtime: true}
	if got, want := node.RemoveCommand(), "mise unuse --global node"; got != want {
		t.Fatalf("remove command = %q, want %q", got, want)
	}
}

func TestBuildActionPlan(t *testing.T) {
	tools := []domain.Tool{
		{ID: "tmux", Name: "tmux", Binary: "tmux", Backend: domain.BackendAPT, Package: "tmux", Sudo: true},
		{ID: "codex", Name: "Codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
		{
			ID: "claude-code", Name: "Claude Code", Binary: "claude", Backend: domain.BackendVendor,
			InstallCmd: "install claude", UpdateCmd: "update claude", RemoveCmd: "remove claude",
		},
		{ID: "quotary", Name: "Quotary", Binary: "quotary", Backend: domain.BackendSource, SourceDir: "~/repos/quotary"},
	}
	states := map[string]domain.ToolState{
		"tmux":        {LatestVersion: "3.4"},
		"codex":       {InstalledVersion: "0.163.0", LatestVersion: "0.165.0"},
		"claude-code": {InstalledVersion: "2.1.289", LatestVersion: "2.1.289"},
		"quotary":     {LatestVersion: "0.1.0-dev"},
	}
	actions := map[string]domain.DesiredAction{
		"tmux":        domain.ActionInstall,
		"codex":       domain.ActionUpdate,
		"claude-code": domain.ActionRemove,
		"quotary":     domain.ActionInstall,
	}

	plan := domain.BuildActionPlan(tools, states, actions, false, "2026.10.1")

	if plan.BootstrapStep == nil {
		t.Fatal("expected a mise bootstrap step")
	}
	if plan.BootstrapStep.ToVersion != "2026.10.1" {
		t.Fatalf("bootstrap version = %q", plan.BootstrapStep.ToVersion)
	}
	if plan.BootstrapStep.Command != domain.BootstrapMiseCommand {
		t.Fatalf("bootstrap command = %q", plan.BootstrapStep.Command)
	}

	installs, updates, removals := plan.Counts()
	if installs != 2 || updates != 1 || removals != 1 {
		t.Fatalf("counts = (%d, %d, %d), want (2, 1, 1)", installs, updates, removals)
	}
	if plan.TotalSteps() != 5 {
		t.Fatalf("TotalSteps() = %d, want 5", plan.TotalSteps())
	}
	if !plan.NeedsSudo() {
		t.Fatal("plan with an apt install should need sudo")
	}
	if plan.IsEmpty() {
		t.Fatal("plan should not be empty")
	}

	if len(plan.Installations) != 2 {
		t.Fatalf("installations = %d", len(plan.Installations))
	}
	if plan.Installations[0].Tool.ID != "tmux" || plan.Installations[1].Tool.ID != "quotary" {
		t.Fatalf("installation order = %q, %q", plan.Installations[0].Tool.ID, plan.Installations[1].Tool.ID)
	}
	if plan.Installations[0].Command != "sudo apt-get install -y tmux" {
		t.Fatalf("tmux command = %q", plan.Installations[0].Command)
	}
	if plan.Installations[1].Command != "go -C ~/repos/quotary build -o ~/.local/bin/quotary ./cmd/quotary" {
		t.Fatalf("quotary command = %q", plan.Installations[1].Command)
	}

	if len(plan.Updates) != 1 {
		t.Fatalf("updates = %d", len(plan.Updates))
	}
	update := plan.Updates[0]
	if update.FromVersion != "0.163.0" || update.ToVersion != "0.165.0" {
		t.Fatalf("update versions = %q -> %q", update.FromVersion, update.ToVersion)
	}
	if update.Command != "mise upgrade npm:@openai/codex" {
		t.Fatalf("update command = %q", update.Command)
	}

	if len(plan.Removals) != 1 || plan.Removals[0].Command != "remove claude" {
		t.Fatalf("removals = %#v", plan.Removals)
	}

	steps := plan.Steps()
	if len(steps) != 5 {
		t.Fatalf("steps = %d", len(steps))
	}
	if steps[0].Action != domain.ActionInstall || steps[0].Tool.ID != "mise" {
		t.Fatalf("first step = %#v", steps[0])
	}
	if steps[1].Tool.ID != "tmux" || steps[2].Tool.ID != "quotary" {
		t.Fatalf("install step order = %q, %q", steps[1].Tool.ID, steps[2].Tool.ID)
	}
}

// TestBuildActionPlanMigratesUnmanagedUpdates verifies that an update
// queued against an installation the catalog backend does not own (an
// external PATH binary) becomes a migration: the step keeps the update
// action and version range but carries the install command, because
// upgrade-only commands (mise upgrade, apt --only-upgrade) are no-ops for
// tools their backend never installed.
func TestBuildActionPlanMigratesUnmanagedUpdates(t *testing.T) {
	tools := []domain.Tool{
		{ID: "dust", Name: "dust", Binary: "dust", Backend: domain.BackendMiseAqua, Package: "bootandy/dust"},
		{ID: "tig", Name: "tig", Binary: "tig", Backend: domain.BackendAPT, Package: "tig", Sudo: true},
		{ID: "codex", Name: "Codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
	}
	states := map[string]domain.ToolState{
		"dust":  {InstalledVersion: "1.2.4", LatestVersion: "1.2.6", Provenance: domain.ProvenanceExternal},
		"tig":   {InstalledVersion: "2.5.2", LatestVersion: "2.6.0", Provenance: domain.ProvenanceExternal},
		"codex": {InstalledVersion: "0.163.0", LatestVersion: "0.165.0", Provenance: domain.ProvenanceMise},
	}
	actions := map[string]domain.DesiredAction{
		"dust":  domain.ActionUpdate,
		"tig":   domain.ActionUpdate,
		"codex": domain.ActionUpdate,
	}

	plan := domain.BuildActionPlan(tools, states, actions, true, "")

	if len(plan.Updates) != 3 {
		t.Fatalf("updates = %d, want 3", len(plan.Updates))
	}
	byID := make(map[string]domain.PlanStep, len(plan.Updates))
	for _, step := range plan.Updates {
		byID[step.Tool.ID] = step
	}

	dust := byID["dust"]
	if !dust.Migrate {
		t.Errorf("dust: Migrate = false, want true for external provenance")
	}
	if dust.Command != "mise use --global aqua:bootandy/dust@latest" {
		t.Errorf("dust: command = %q, want install command", dust.Command)
	}
	if dust.FromVersion != "1.2.4" || dust.ToVersion != "1.2.6" {
		t.Errorf("dust: versions = %q -> %q, want 1.2.4 -> 1.2.6", dust.FromVersion, dust.ToVersion)
	}

	tig := byID["tig"]
	if !tig.Migrate {
		t.Errorf("tig: Migrate = false, want true for external provenance")
	}
	if tig.Command != "sudo apt-get install -y tig" {
		t.Errorf("tig: command = %q, want install command", tig.Command)
	}

	codex := byID["codex"]
	if codex.Migrate {
		t.Errorf("codex: Migrate = true, want false for mise provenance")
	}
	if codex.Command != "mise upgrade npm:@openai/codex" {
		t.Errorf("codex: command = %q, want update command", codex.Command)
	}
}

// TestBuildActionPlanStrayBinaries verifies that a migrating update
// records the unmanaged binary that will remain on disk after the managed
// copy is installed, together with a ready-to-run removal command, and
// stays silent when the backend's install would overwrite that very path.
// TestBuildActionPlanRemoveUnmanaged verifies that removing a tool the
// catalog backend does not own never synthesizes the backend's remove
// command (a successful no-op): an external binary is deleted directly,
// and an install owned by a different manager is blocked with a reason.
// TestDiscoveredRemovalCommandFlowsToPlan verifies a removal command
// discovered during inspection (e.g. npm uninstall for an npm-global
// stray) is what plan steps display and execute, for both migrating
// updates (stray) and unmanaged removes.
func TestDiscoveredRemovalCommandFlowsToPlan(t *testing.T) {
	tool := domain.Tool{ID: "copilot-cli", Binary: "copilot", Backend: domain.BackendMiseNPM, Package: "@github/copilot"}
	state := domain.ToolState{
		InstalledVersion: "1.0.91", LatestVersion: "1.0.98",
		BinaryPath:     "/home/u/.nvm/versions/node/v24/bin/copilot",
		Provenance:     domain.ProvenanceExternal,
		Owner:          domain.OwnerNPM,
		RemovalCommand: "/home/u/.nvm/versions/node/v24/bin/npm uninstall -g --prefix /home/u/.nvm/versions/node/v24 @github/copilot",
	}
	states := map[string]domain.ToolState{tool.ID: state}

	update := domain.BuildActionPlan([]domain.Tool{tool}, states,
		map[string]domain.DesiredAction{tool.ID: domain.ActionUpdate}, true, "")
	if len(update.Updates) != 1 {
		t.Fatalf("updates = %d, want 1", len(update.Updates))
	}
	if got := update.Updates[0].StrayRemovalCommand(); got != state.RemovalCommand {
		t.Errorf("StrayRemovalCommand() = %q, want discovered %q", got, state.RemovalCommand)
	}

	remove := domain.BuildActionPlan([]domain.Tool{tool}, states,
		map[string]domain.DesiredAction{tool.ID: domain.ActionRemove}, true, "")
	if len(remove.Removals) != 1 {
		t.Fatalf("removals = %d, want 1", len(remove.Removals))
	}
	if remove.Removals[0].Command != state.RemovalCommand {
		t.Errorf("remove Command = %q, want discovered %q", remove.Removals[0].Command, state.RemovalCommand)
	}

	shadowed := state
	shadowed.ShadowedBy, shadowed.ShadowOwner = state.BinaryPath, domain.OwnerNPM
	shadowed.ShadowVersion = state.InstalledVersion
	shadowed.InstalledVersion = "1.0.98"
	if got := shadowed.ShadowRemovalCommand(tool); got != state.RemovalCommand {
		t.Errorf("ShadowRemovalCommand() = %q, want discovered %q", got, state.RemovalCommand)
	}
}

// TestActionPlanNeedsSudoCoversStrayRemoval verifies the sudo pre-flight
// also triggers for opted-in stray removals in system directories.
func TestActionPlanNeedsSudoCoversStrayRemoval(t *testing.T) {
	step := domain.PlanStep{
		Tool:            domain.Tool{ID: "lazygit", Backend: domain.BackendMiseAqua},
		Action:          domain.ActionUpdate,
		StrayBinaryPath: "/usr/local/bin/lazygit",
		StrayOwner:      domain.OwnerStandalone,
	}
	plan := domain.ActionPlan{Updates: []domain.PlanStep{step}}
	if plan.NeedsSudo() {
		t.Fatal("NeedsSudo = true without the stray opt-in")
	}
	plan.RemoveStrays = true
	if !plan.NeedsSudo() {
		t.Fatal("NeedsSudo = false with a system-path stray opt-in")
	}

	step.StrayBinaryPath = "/home/u/.local/bin/lazygit"
	plan = domain.ActionPlan{Updates: []domain.PlanStep{step}, RemoveStrays: true}
	if plan.NeedsSudo() {
		t.Fatal("NeedsSudo = true for a user-owned stray")
	}

	step.StrayBinaryPath, step.StrayOwner = "/usr/local/bin/codex", domain.OwnerNPM
	step.StrayRemoval = "/usr/local/bin/npm uninstall -g --prefix /usr/local @openai/codex"
	plan = domain.ActionPlan{Updates: []domain.PlanStep{step}, RemoveStrays: true}
	if plan.NeedsSudo() {
		t.Fatal("NeedsSudo = true for an npm that runs as the user")
	}
}

func TestBuildActionPlanRemoveUnmanaged(t *testing.T) {
	tests := []struct {
		name        string
		tool        domain.Tool
		state       domain.ToolState
		wantRemove  string
		wantCommand string
		wantSudo    bool
		wantBlocked bool
	}{
		{
			name: "npm copy without a way to uninstall it is blocked",
			tool: domain.Tool{ID: "gemini-cli", Binary: "gemini", Backend: domain.BackendMiseNPM, Package: "@google/gemini-cli"},
			state: domain.ToolState{
				InstalledVersion: "0.43.0", Provenance: domain.ProvenanceExternal, Owner: domain.OwnerNPM,
				BinaryPath: "/home/u/.nvm/versions/node/v24/bin/gemini",
			},
			wantBlocked: true,
		},
		{
			name: "npm in a system directory runs as the user when its command says so",
			tool: domain.Tool{ID: "gemini-cli", Binary: "gemini", Backend: domain.BackendMiseNPM, Package: "@google/gemini-cli"},
			state: domain.ToolState{
				InstalledVersion: "0.43.0", Provenance: domain.ProvenanceExternal, Owner: domain.OwnerNPM,
				BinaryPath:     "/usr/local/bin/gemini",
				RemovalCommand: "/usr/local/bin/npm uninstall -g --prefix /usr/local @google/gemini-cli",
			},
			wantRemove:  "/usr/local/bin/gemini",
			wantCommand: "/usr/local/bin/npm uninstall -g --prefix /usr/local @google/gemini-cli",
		},
		{
			name: "external system binary deletes with sudo",
			tool: domain.Tool{ID: "tig", Binary: "tig", Backend: domain.BackendAPT, Package: "tig"},
			state: domain.ToolState{
				InstalledVersion: "2.5.2", Provenance: domain.ProvenanceExternal, Owner: domain.OwnerStandalone,
				BinaryPath: "/usr/local/bin/tig",
			},
			wantRemove:  "/usr/local/bin/tig",
			wantCommand: "sudo rm /usr/local/bin/tig",
			wantSudo:    true,
		},
		{
			name: "apt-owned binary for a mise tool is blocked",
			tool: domain.Tool{ID: "dust", Binary: "dust", Backend: domain.BackendMiseAqua, Package: "bootandy/dust"},
			state: domain.ToolState{
				InstalledVersion: "1.2.4", Provenance: domain.ProvenanceAPT,
				BinaryPath: "/usr/bin/dust", ProvenanceDetail: "APT package (du-dust)",
			},
			wantBlocked: true,
		},
		{
			name: "managed remove stays on the backend command",
			tool: domain.Tool{ID: "codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
			state: domain.ToolState{
				InstalledVersion: "0.163.0", Provenance: domain.ProvenanceMise,
				BinaryPath: "/home/u/.local/share/mise/shims/codex",
			},
			wantCommand: "mise unuse --global npm:@openai/codex && mise prune --tools --yes npm:@openai/codex",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			states := map[string]domain.ToolState{test.tool.ID: test.state}
			actions := map[string]domain.DesiredAction{test.tool.ID: domain.ActionRemove}
			plan := domain.BuildActionPlan([]domain.Tool{test.tool}, states, actions, true, "")
			if len(plan.Removals) != 1 {
				t.Fatalf("removals = %d, want 1", len(plan.Removals))
			}
			step := plan.Removals[0]
			if step.RemovePath != test.wantRemove {
				t.Errorf("RemovePath = %q, want %q", step.RemovePath, test.wantRemove)
			}
			if test.wantBlocked {
				if step.Blocked == "" {
					t.Errorf("Blocked is empty, want a reason (step %+v)", step)
				}
				if step.Command != "" {
					t.Errorf("Command = %q, want empty for a blocked step", step.Command)
				}
				return
			}
			if step.Blocked != "" {
				t.Errorf("Blocked = %q, want empty", step.Blocked)
			}
			if step.Command != test.wantCommand {
				t.Errorf("Command = %q, want %q", step.Command, test.wantCommand)
			}
			if step.Sudo != test.wantSudo && test.wantRemove != "" {
				t.Errorf("Sudo = %v, want %v", step.Sudo, test.wantSudo)
			}
		})
	}
}

func TestBuildActionPlanStrayBinaries(t *testing.T) {
	tests := []struct {
		name       string
		tool       domain.Tool
		provenance domain.Provenance
		owner      domain.Owner
		binaryPath string
		wantStray  string
		wantRemove string
	}{
		{
			name:       "mise tool stray in /usr/bin",
			tool:       domain.Tool{ID: "dust", Binary: "dust", Backend: domain.BackendMiseAqua, Package: "bootandy/dust"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerUnknown,
			binaryPath: "/usr/bin/dust",
			wantStray:  "/usr/bin/dust",
			wantRemove: "",
		},
		{
			name:       "mise tool stray in /usr/local/bin",
			tool:       domain.Tool{ID: "broot", Binary: "broot", Backend: domain.BackendMiseUbi, Package: "Canop/broot"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerStandalone,
			binaryPath: "/usr/local/bin/broot",
			wantStray:  "/usr/local/bin/broot",
			wantRemove: "sudo rm /usr/local/bin/broot",
		},
		{
			name:       "apt tool stray outside system dirs",
			tool:       domain.Tool{ID: "tig", Binary: "tig", Backend: domain.BackendAPT, Package: "tig"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerStandalone,
			binaryPath: "/usr/local/bin/tig",
			wantStray:  "/usr/local/bin/tig",
			wantRemove: "sudo rm /usr/local/bin/tig",
		},
		{
			name:       "apt tool in system dir is overwritten by apt",
			tool:       domain.Tool{ID: "tmux", Binary: "tmux", Backend: domain.BackendAPT, Package: "tmux"},
			provenance: domain.ProvenanceExternal,
			binaryPath: "/usr/bin/tmux",
			wantStray:  "",
			wantRemove: "",
		},
		{
			name:       "npm tool stray under nvm is not deleted without npm",
			tool:       domain.Tool{ID: "codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerNPM,
			binaryPath: "/home/u/.nvm/versions/node/v24/bin/codex",
			wantStray:  "/home/u/.nvm/versions/node/v24/bin/codex",
			wantRemove: "",
		},
		{
			name:       "vendor tool in install dir is overwritten by installer",
			tool:       domain.Tool{ID: "claude-code", Binary: "claude", Backend: domain.BackendVendor, InstallCmd: "install claude", UpdateCmd: "update claude"},
			provenance: domain.ProvenanceExternal,
			binaryPath: "/home/u/.local/bin/claude",
			wantStray:  "",
			wantRemove: "",
		},
		{
			name:       "vendor tool stray outside install dir",
			tool:       domain.Tool{ID: "claude-code", Binary: "claude", Backend: domain.BackendVendor, InstallCmd: "install claude", UpdateCmd: "update claude"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerUnknown,
			binaryPath: "/opt/claude/bin/claude",
			wantStray:  "/opt/claude/bin/claude",
			wantRemove: "",
		},
		{
			name:       "source tool stray outside install dir",
			tool:       domain.Tool{ID: "quotary", Binary: "quotary", Backend: domain.BackendSource, SourceDir: "~/repos/quotary"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerStandalone,
			binaryPath: "/usr/local/bin/quotary",
			wantStray:  "/usr/local/bin/quotary",
			wantRemove: "sudo rm /usr/local/bin/quotary",
		},
		{
			name:       "another mise entry's shim runs the new copy",
			tool:       domain.Tool{ID: "dust", Binary: "dust", Backend: domain.BackendMiseAqua, Package: "bootandy/dust"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerUnknown,
			binaryPath: "/home/u/.local/share/mise/shims/dust",
			wantStray:  "",
			wantRemove: "",
		},
		{
			name:       "vendor tool outside its vendor_path is a stray",
			tool:       domain.Tool{ID: "opencode", Binary: "opencode", Backend: domain.BackendVendor, VendorPath: "~/.opencode/bin/opencode", InstallCmd: "install", UpdateCmd: "update"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerStandalone,
			binaryPath: "/home/u/.local/bin/opencode",
			wantStray:  "/home/u/.local/bin/opencode",
			wantRemove: "rm /home/u/.local/bin/opencode",
		},
		{
			name:       "managed mise tool has no stray",
			tool:       domain.Tool{ID: "codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
			provenance: domain.ProvenanceMise,
			binaryPath: "/home/u/.local/share/mise/shims/codex",
			wantStray:  "",
			wantRemove: "",
		},
		{
			name:       "stray path with space is quoted",
			tool:       domain.Tool{ID: "foo", Binary: "foo", Backend: domain.BackendMiseAqua, Package: "example/foo"},
			provenance: domain.ProvenanceExternal,
			owner:      domain.OwnerStandalone,
			binaryPath: "/home/u/my tools/foo",
			wantStray:  "/home/u/my tools/foo",
			wantRemove: "rm '/home/u/my tools/foo'",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			states := map[string]domain.ToolState{
				test.tool.ID: {
					InstalledVersion: "1.0.0",
					LatestVersion:    "2.0.0",
					BinaryPath:       test.binaryPath,
					Provenance:       test.provenance,
					Owner:            test.owner,
				},
			}
			actions := map[string]domain.DesiredAction{test.tool.ID: domain.ActionUpdate}
			plan := domain.BuildActionPlan([]domain.Tool{test.tool}, states, actions, true, "")
			if len(plan.Updates) != 1 {
				t.Fatalf("updates = %d, want 1", len(plan.Updates))
			}
			step := plan.Updates[0]
			if step.StrayBinaryPath != test.wantStray {
				t.Errorf("StrayBinaryPath = %q, want %q", step.StrayBinaryPath, test.wantStray)
			}
			if got := step.StrayRemovalCommand(); got != test.wantRemove {
				t.Errorf("StrayRemovalCommand() = %q, want %q", got, test.wantRemove)
			}
		})
	}
}

func TestBuildActionPlanBootstrapRules(t *testing.T) {
	miseTool := domain.Tool{ID: "codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"}
	uvTool := domain.Tool{ID: "browser-use", Binary: "browser-use", Backend: domain.BackendUV, Package: "browser-use"}
	aptTool := domain.Tool{ID: "tmux", Binary: "tmux", Backend: domain.BackendAPT, Package: "tmux"}

	t.Run("installed mise skips bootstrap", func(t *testing.T) {
		plan := domain.BuildActionPlan(
			[]domain.Tool{miseTool},
			map[string]domain.ToolState{"codex": {LatestVersion: "1.0.0"}},
			map[string]domain.DesiredAction{"codex": domain.ActionInstall},
			true,
			"2026.10.1",
		)
		if plan.BootstrapStep != nil {
			t.Fatal("bootstrap should be skipped when mise is installed")
		}
	})

	t.Run("apt only does not bootstrap", func(t *testing.T) {
		plan := domain.BuildActionPlan(
			[]domain.Tool{aptTool},
			map[string]domain.ToolState{"tmux": {LatestVersion: "3.4"}},
			map[string]domain.DesiredAction{"tmux": domain.ActionInstall},
			false,
			"2026.10.1",
		)
		if plan.BootstrapStep != nil {
			t.Fatal("apt-only plan should not bootstrap mise")
		}
	})

	t.Run("uv requires mise", func(t *testing.T) {
		plan := domain.BuildActionPlan(
			[]domain.Tool{uvTool},
			map[string]domain.ToolState{"browser-use": {LatestVersion: "0.13.1"}},
			map[string]domain.DesiredAction{"browser-use": domain.ActionInstall},
			false,
			"2026.10.1",
		)
		if plan.BootstrapStep == nil {
			t.Fatal("uv plan should bootstrap mise")
		}
	})

	t.Run("explicit bootstrap request", func(t *testing.T) {
		plan := domain.BuildActionPlan(
			nil,
			nil,
			map[string]domain.DesiredAction{"mise": domain.ActionInstall},
			false,
			"2026.10.1",
		)
		if plan.BootstrapStep == nil {
			t.Fatal("explicit bootstrap request should add a bootstrap step")
		}
		if plan.TotalSteps() != 1 {
			t.Fatalf("TotalSteps() = %d", plan.TotalSteps())
		}
		if plan.IsEmpty() {
			t.Fatal("bootstrap-only plan should not be empty")
		}
	})

	t.Run("none actions are ignored", func(t *testing.T) {
		plan := domain.BuildActionPlan(
			[]domain.Tool{miseTool},
			map[string]domain.ToolState{"codex": {InstalledVersion: "1.0.0", LatestVersion: "1.0.0"}},
			map[string]domain.DesiredAction{"codex": domain.ActionNone},
			false,
			"2026.10.1",
		)
		if !plan.IsEmpty() {
			t.Fatalf("plan should be empty: %#v", plan)
		}
	})
}

func TestAptStepAlwaysNeedsSudo(t *testing.T) {
	tool := domain.Tool{ID: "tmux", Binary: "tmux", Backend: domain.BackendAPT, Package: "tmux", Sudo: false}
	plan := domain.BuildActionPlan(
		[]domain.Tool{tool},
		map[string]domain.ToolState{"tmux": {InstalledVersion: "3.4", LatestVersion: "3.4"}},
		map[string]domain.DesiredAction{"tmux": domain.ActionRemove},
		true,
		"",
	)
	if len(plan.Removals) != 1 {
		t.Fatalf("removals = %d", len(plan.Removals))
	}
	if !plan.Removals[0].Sudo {
		t.Fatal("apt removal should be marked sudo")
	}
}

func TestPlanStepOrderingIsStableWithinBackend(t *testing.T) {
	tools := []domain.Tool{
		{ID: "a", Binary: "a", Backend: domain.BackendMiseAqua, Package: "owner/a"},
		{ID: "b", Binary: "b", Backend: domain.BackendMiseNPM, Package: "b"},
		{ID: "c", Binary: "c", Backend: domain.BackendMiseAqua, Package: "owner/c"},
	}
	actions := map[string]domain.DesiredAction{
		"a": domain.ActionInstall,
		"b": domain.ActionInstall,
		"c": domain.ActionInstall,
	}
	plan := domain.BuildActionPlan(tools, nil, actions, true, "")
	got := []string{plan.Installations[0].Tool.ID, plan.Installations[1].Tool.ID, plan.Installations[2].Tool.ID}
	want := []string{"a", "b", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("install order = %v, want %v", got, want)
	}
}

func TestToolRequest(t *testing.T) {
	tests := []struct {
		name string
		tool domain.Tool
		want string
	}{
		{"empty defaults to latest", domain.Tool{}, "latest"},
		{"lts is kept", domain.Tool{VersionRequest: "lts"}, "lts"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.tool.Request(); got != test.want {
				t.Fatalf("Request() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestIsRuntimeID(t *testing.T) {
	for id, want := range map[string]bool{"node": true, "uv": true, "mytool": false, "": false} {
		if got := domain.IsRuntimeID(id); got != want {
			t.Errorf("IsRuntimeID(%q) = %v, want %v", id, got, want)
		}
	}
}

func runtimeTestTools() []domain.Tool {
	return []domain.Tool{
		{ID: "node", Name: "Node.js", Binary: "node", Backend: domain.BackendMiseGitHub, Package: "node", Runtime: true, VersionRequest: "lts"},
		{ID: "uv", Name: "uv", Binary: "uv", Backend: domain.BackendMiseGitHub, Package: "uv", Runtime: true},
		{ID: "codex", Name: "Codex", Binary: "codex", Backend: domain.BackendMiseNPM, Package: "@openai/codex"},
		{ID: "pi", Name: "Pi", Binary: "pi", Backend: domain.BackendMiseNPM, Package: "@mariozechner/pi"},
		{ID: "visidata", Name: "VisiData", Binary: "vd", Backend: domain.BackendUV, Package: "visidata"},
	}
}

func TestRuntimeDependents(t *testing.T) {
	tools := runtimeTestTools()
	tests := []struct {
		name    string
		runtime string
		states  map[string]domain.ToolState
		want    []string
	}{
		{
			name:    "node needed by installed npm tool",
			runtime: "node",
			states:  map[string]domain.ToolState{"codex": {InstalledVersion: "0.1.0"}},
			want:    []string{"codex"},
		},
		{
			name:    "uv needed by installed uv tool",
			runtime: "uv",
			states:  map[string]domain.ToolState{"visidata": {InstalledVersion: "3.0"}},
			want:    []string{"visidata"},
		},
		{
			name:    "nothing installed",
			runtime: "node",
			states:  map[string]domain.ToolState{"codex": {LatestVersion: "0.2.0"}},
			want:    nil,
		},
		{
			name:    "uv tool does not need node",
			runtime: "node",
			states:  map[string]domain.ToolState{"visidata": {InstalledVersion: "3.0"}},
			want:    nil,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var runtime domain.Tool
			for _, tool := range tools {
				if tool.ID == test.runtime {
					runtime = tool
				}
			}
			got := domain.RuntimeDependents(runtime, tools, test.states)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("RuntimeDependents = %v, want %v", got, test.want)
			}
		})
	}
}

func TestBuildActionPlanBlocksRuntimeRemoval(t *testing.T) {
	tools := runtimeTestTools()
	states := map[string]domain.ToolState{
		"node":  {InstalledVersion: "24.22.0", Provenance: domain.ProvenanceMise},
		"codex": {InstalledVersion: "0.1.0", Provenance: domain.ProvenanceMise},
	}
	plan := domain.BuildActionPlan(tools, states, map[string]domain.DesiredAction{"node": domain.ActionRemove}, true, "2026.10.1")
	steps := plan.Steps()
	if len(steps) != 1 || !strings.Contains(steps[0].Blocked, "codex") {
		t.Fatalf("steps = %+v, want one step blocked by codex", steps)
	}

	delete(states, "codex")
	plan = domain.BuildActionPlan(tools, states, map[string]domain.DesiredAction{"node": domain.ActionRemove}, true, "2026.10.1")
	if steps := plan.Steps(); len(steps) != 1 || steps[0].Blocked != "" {
		t.Fatalf("steps = %+v, want an unblocked removal without dependents", steps)
	}
}

func TestBuildActionPlanBlocksExternalRuntimeUpdate(t *testing.T) {
	tools := runtimeTestTools()
	states := map[string]domain.ToolState{
		"node": {InstalledVersion: "20.1.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceExternal, BinaryPath: "/home/u/.nvm/versions/node/v20/bin/node"},
	}
	for _, action := range []domain.DesiredAction{domain.ActionUpdate, domain.ActionRemove} {
		plan := domain.BuildActionPlan(tools, states, map[string]domain.DesiredAction{"node": action}, true, "2026.10.1")
		if steps := plan.Steps(); len(steps) != 1 || steps[0].Blocked == "" || steps[0].RemovePath != "" {
			t.Fatalf("%s steps = %+v, want one blocked step with no direct removal", action, steps)
		}
	}

	mise := map[string]domain.ToolState{"node": {InstalledVersion: "24.22.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceMise}}
	plan := domain.BuildActionPlan(tools, mise, map[string]domain.DesiredAction{"node": domain.ActionUpdate}, true, "2026.10.1")
	if steps := plan.Steps(); len(steps) != 1 || steps[0].Blocked != "" || steps[0].Migrate {
		t.Fatalf("mise-owned update steps = %+v, want an unblocked in-place update", steps)
	}
}
