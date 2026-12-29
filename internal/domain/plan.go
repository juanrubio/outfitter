package domain

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// BootstrapMiseCommand is the internal command used by the Plan & Apply view
// for the verified mise bootstrapper.
const BootstrapMiseCommand = "outfitter internal-bootstrap mise"

// PlanStep is one executable action in an ActionPlan.
type PlanStep struct {
	Tool        Tool          `json:"tool"`
	Action      DesiredAction `json:"action"`
	FromVersion string        `json:"from_version,omitempty"`
	ToVersion   string        `json:"to_version,omitempty"`
	Command     string        `json:"command"`
	Sudo        bool          `json:"sudo"`
	// Migrate marks an update step whose discovered installation is not
	// owned by the tool's catalog backend (for example an external PATH
	// binary). Such a step executes the backend's install command instead
	// of its upgrade-only command, which would silently change nothing.
	Migrate bool `json:"migrate,omitempty"`
	// StrayBinaryPath is the unmanaged binary that remains on disk after
	// a migrating update installs the managed copy elsewhere. It is
	// empty when the install overwrites the discovered path (or the step
	// is not a migration), so no cleanup warning is needed.
	StrayBinaryPath string `json:"stray_binary_path,omitempty"`
	// StrayRemoval overrides the rm command derived from
	// StrayBinaryPath when discovery found a manager-specific removal
	// (for example npm uninstall for an npm-global stray).
	StrayRemoval string `json:"stray_removal,omitempty"`
	// StrayOwner is who installed the stray, which decides whether it may be
	// deleted.
	StrayOwner Owner `json:"stray_owner,omitempty"`
	// RemovePath, when set on a remove step, is the discovered binary
	// file to delete directly because no backend owns the installation.
	// The step's Command is the matching rm command.
	RemovePath string `json:"remove_path,omitempty"`
	// Blocked, when non-empty, explains why the step cannot run (for
	// example a remove whose install is owned by a different manager).
	// Adapters must fail blocked steps with this reason instead of
	// executing anything.
	Blocked string `json:"blocked,omitempty"`
	// LegacySpec is the removed-backend mise entry this step must clean up.
	LegacySpec string `json:"legacy_spec,omitempty"`
}

// RemovesWithMise reports whether the step asks mise to delete the tool's files.
// A runtime is only taken out of the config.
func (s PlanStep) RemovesWithMise() bool {
	return s.Action == ActionRemove && s.RemovePath == "" && !s.Tool.Runtime && s.Tool.Backend.Owner() == OwnerMise
}

// NeedsSudo reports whether a removal command asks for elevated privileges.
func NeedsSudo(command string) bool {
	return strings.HasPrefix(command, "sudo ")
}

// inSystemDirectory reports whether deleting path requires elevated privileges
// because it lives in a system-owned directory.
func inSystemDirectory(path string) bool {
	for _, systemPrefix := range []string{"/usr/", "/bin/", "/sbin/", "/opt/"} {
		if strings.HasPrefix(path, systemPrefix) {
			return true
		}
	}
	return false
}

// RemovalCommand returns the shell command that deletes the binary at
// path, ready for the user to run. It returns "" for an empty path.
func RemovalCommand(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	prefix := "rm "
	if inSystemDirectory(path) {
		prefix = "sudo rm "
	}
	return prefix + ShellQuotePath(path)
}

// ShellQuotePath returns the path unchanged when it needs no quoting, or
// single-quoted (with embedded quotes escaped) otherwise.
func ShellQuotePath(path string) string {
	if strings.IndexFunc(path, func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return false
		}
		switch r {
		case '/', '.', '_', '-', '@', '%', '+', '=', ':', ',':
			return false
		}
		return true
	}) < 0 {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// strayBinaryPath returns the discovered binary path that a migrating
// install leaves behind, or "" when the backend's install overwrites the
// discovered path.
func strayBinaryPath(tool Tool, state ToolState) string {
	path := strings.TrimSpace(state.BinaryPath)
	if path == "" {
		return ""
	}
	switch tool.Backend {
	case BackendAPT:
		// apt installs into the system directories, overwriting a stray
		// binary discovered there.
		switch filepath.Dir(path) {
		case "/usr/bin", "/bin", "/usr/sbin", "/sbin":
			return ""
		}
		return path
	case BackendVendor, BackendSource:
		// Vendor installers and source builds place the binary in the
		// user install directory, overwriting a stray discovered there.
		if tool.VendorPath == "" && strings.Contains(filepath.ToSlash(path), "/.local/bin/") {
			return ""
		}
		return path
	default:
		// A shim serves whatever mise manages, so it now runs the new copy.
		// Any other copy stays: mise and uv keep theirs elsewhere.
		if strings.Contains(filepath.ToSlash(path), "/mise/shims/") {
			return ""
		}
		return path
	}
}

// ActionPlan is the ordered, dry-run representation of a pending plan.
type ActionPlan struct {
	BootstrapStep *PlanStep  `json:"bootstrap,omitempty"`
	Installations []PlanStep `json:"installations"`
	Updates       []PlanStep `json:"updates"`
	Removals      []PlanStep `json:"removals"`
	// RemoveStrays opts in to deleting stray binaries (steps'
	// StrayBinaryPath) after their steps succeed. Off by default;
	// callers set it from an explicit user choice.
	RemoveStrays bool `json:"remove_strays,omitempty"`
}

// NeedsSudo reports whether any step requires elevated privileges.
func (p ActionPlan) NeedsSudo() bool {
	for _, step := range p.Steps() {
		if step.Sudo {
			return true
		}
		if p.RemoveStrays && NeedsSudo(step.StrayRemovalCommand()) {
			return true
		}
	}
	return false
}

// StraySteps returns the steps whose stray binaries may be deleted, in
// execution order.
func (p ActionPlan) StraySteps() []PlanStep {
	var strays []PlanStep
	for _, step := range p.Steps() {
		if step.StrayRemovable() {
			strays = append(strays, step)
		}
	}
	return strays
}

// TotalSteps returns the number of executable steps, including a bootstrap.
func (p ActionPlan) TotalSteps() int {
	total := len(p.Installations) + len(p.Updates) + len(p.Removals)
	if p.BootstrapStep != nil {
		total++
	}
	return total
}

// Counts returns the number of queued installs, updates, and removals. The
// mise bootstrap step is reported separately and is not counted as a tool
// installation.
func (p ActionPlan) Counts() (installs, updates, removals int) {
	return len(p.Installations), len(p.Updates), len(p.Removals)
}

// IsEmpty reports whether the plan has no tool actions.
func (p ActionPlan) IsEmpty() bool {
	return p.TotalSteps() == 0
}

// Steps returns every step in execution order.
func (p ActionPlan) Steps() []PlanStep {
	steps := make([]PlanStep, 0, p.TotalSteps())
	if p.BootstrapStep != nil {
		steps = append(steps, *p.BootstrapStep)
	}
	steps = append(steps, p.Installations...)
	steps = append(steps, p.Updates...)
	steps = append(steps, p.Removals...)
	return steps
}

// InstallCommand returns the configured install command or a canonical command
// derived from the tool's backend and package.
func (t Tool) InstallCommand() string {
	if t.InstallCmd != "" {
		return t.InstallCmd
	}
	return DefaultInstallCommand(t)
}

// UpdateCommand returns the configured update command or a canonical command
// derived from the tool's backend and package.
func (t Tool) UpdateCommand() string {
	if t.UpdateCmd != "" {
		return t.UpdateCmd
	}
	return DefaultUpdateCommand(t)
}

// RemoveCommand returns the configured remove command or a canonical command
// derived from the tool's backend and package. A mise tool is always removed
// with the canonical one, so an older exported catalog can't show another.
func (t Tool) RemoveCommand() string {
	if t.RemoveCmd != "" && t.Backend.Owner() != OwnerMise {
		return t.RemoveCmd
	}
	return DefaultRemoveCommand(t)
}

// CommandFor returns the command for a desired action.
func (t Tool) CommandFor(action DesiredAction) string {
	switch action {
	case ActionInstall:
		return t.InstallCommand()
	case ActionUpdate:
		return t.UpdateCommand()
	case ActionRemove:
		return t.RemoveCommand()
	default:
		return ""
	}
}

// DefaultInstallCommand synthesizes the canonical install command for a
// backend when the catalog does not provide a custom command.
func DefaultInstallCommand(t Tool) string {
	switch t.Backend {
	case BackendMiseAqua, BackendMiseUbi, BackendMiseGitHub, BackendMiseNPM:
		spec := miseSpec(t)
		if spec == "" {
			return ""
		}
		return "mise use --global " + spec + "@" + t.Request()
	case BackendUV:
		if t.Package == "" {
			return ""
		}
		return "mise x uv -- uv tool install " + t.Package
	case BackendAPT:
		if t.Package == "" {
			return ""
		}
		return "sudo apt-get install -y " + t.Package
	case BackendSource:
		return sourceBuildCommand(t)
	case BackendVendor:
		return ""
	default:
		return ""
	}
}

// DefaultUpdateCommand synthesizes the canonical update command for a backend.
func DefaultUpdateCommand(t Tool) string {
	if t.UsesGlobalMise() {
		return "mise upgrade --global " + ShellQuotePath(miseSpec(t))
	}
	switch t.Backend {
	case BackendMiseAqua, BackendMiseUbi, BackendMiseGitHub, BackendMiseNPM:
		spec := miseSpec(t)
		if spec == "" {
			return ""
		}
		return "mise upgrade " + spec
	case BackendUV:
		if t.Package == "" {
			return ""
		}
		return "mise x uv -- uv tool upgrade " + t.Package
	case BackendAPT:
		if t.Package == "" {
			return ""
		}
		return "sudo apt-get install --only-upgrade -y " + t.Package
	case BackendSource:
		return sourceBuildCommand(t)
	case BackendVendor:
		return ""
	default:
		return ""
	}
}

// MiseRemoveArgs returns the arguments of the mise commands that remove one of
// the tool's entries. The plan shows them, and the adapter runs them.
//
// "mise unuse" often leaves the files, and they would still look installed, so
// "mise prune" deletes them, unless another config needs them or they are
// running. A runtime isn't pruned: that would also delete the user's other
// versions of Node, with the packages that npm installed in them.
func (t Tool) MiseRemoveArgs(spec string) [][]string {
	args := [][]string{{"unuse", "--global", spec}}
	if !t.Runtime {
		args = append(args, []string{"prune", "--tools", "--yes", spec})
	}
	return args
}

func (t Tool) miseRemoveCommand(spec string) string {
	var commands []string
	for _, args := range t.MiseRemoveArgs(ShellQuotePath(spec)) {
		commands = append(commands, "mise "+strings.Join(args, " "))
	}
	return strings.Join(commands, " && ")
}

// DefaultRemoveCommand synthesizes the canonical removal command for a
// backend. Vendor installers are deliberately left to an explicit command.
func DefaultRemoveCommand(t Tool) string {
	switch t.Backend {
	case BackendMiseAqua, BackendMiseUbi, BackendMiseGitHub, BackendMiseNPM:
		spec := miseSpec(t)
		if spec == "" {
			return ""
		}
		return t.miseRemoveCommand(spec)
	case BackendUV:
		if t.Package == "" {
			return ""
		}
		return "mise x uv -- uv tool uninstall " + t.Package
	case BackendAPT:
		if t.Package == "" {
			return ""
		}
		return "sudo apt-get remove -y " + t.Package
	case BackendSource:
		if t.Binary == "" {
			return ""
		}
		return fmt.Sprintf("rm -f %s/%s", DefaultInstallDir, t.Binary)
	case BackendVendor:
		return ""
	default:
		return ""
	}
}

func miseSpec(t Tool) string {
	pkg := strings.TrimSpace(t.Package)
	if pkg == "" {
		return ""
	}
	for _, prefix := range []string{"aqua:", "ubi:", "github:", "npm:"} {
		if strings.HasPrefix(pkg, prefix) {
			return pkg
		}
	}

	switch t.Backend {
	case BackendMiseAqua:
		return "aqua:" + pkg
	case BackendMiseUbi:
		return "ubi:" + pkg
	case BackendMiseGitHub:
		// A package without a slash is a mise registry short name: the
		// registry carries per-platform options (e.g. broot's bin_path
		// template) that a full github: spec cannot express.
		if !strings.Contains(pkg, "/") {
			return pkg
		}
		return "github:" + pkg
	case BackendMiseNPM:
		return "npm:" + pkg
	default:
		return pkg
	}
}

func sourceBuildCommand(t Tool) string {
	if t.BuildCmd != "" {
		return t.BuildCmd
	}
	if t.SourceDir != "" {
		target := "./cmd/" + t.Binary
		return fmt.Sprintf("go -C %s build -o %s/%s %s", t.SourceDir, DefaultInstallDir, t.Binary, target)
	}
	if t.Binary == "" {
		return ""
	}
	return fmt.Sprintf("go build -o %s/%s .", DefaultInstallDir, t.Binary)
}

// RuntimeDependents returns the IDs of installed tools that need the given
// runtime: node for mise:npm tools, uv for uv tools. Queued installs do not
// count; only tools already installed depend on the runtime.
func RuntimeDependents(runtime Tool, tools []Tool, states map[string]ToolState) []string {
	backend, ok := runtimeBackends[runtime.ID]
	if !ok {
		return nil
	}
	var dependents []string
	for _, tool := range tools {
		if tool.Backend == backend && states[tool.ID].IsInstalled() {
			dependents = append(dependents, tool.ID)
		}
	}
	return dependents
}

// BuildActionPlan orders queued actions into bootstrap, installation, update,
// and removal phases. System packages are placed before user-space installers
// within each phase so a single sudo verification covers all apt work.
func BuildActionPlan(
	tools []Tool,
	states map[string]ToolState,
	actions map[string]DesiredAction,
	miseInstalled bool,
	miseVersion string,
) ActionPlan {
	plan := ActionPlan{}
	requiresMise := false

	var installs, updates, removals []PlanStep
	for _, tool := range tools {
		action := actions[tool.ID]
		if action == "" || action == ActionNone {
			continue
		}

		state := states[tool.ID]
		step := PlanStep{
			Tool:   tool,
			Action: action,
			Sudo:   tool.Sudo || tool.Backend == BackendAPT,
		}

		if action == ActionRemove && tool.Runtime {
			if dependents := RuntimeDependents(tool, tools, states); len(dependents) > 0 {
				step.FromVersion = state.InstalledVersion
				step.Blocked = "needed by installed tools: " + strings.Join(dependents, ", ")
				removals = append(removals, step)
				continue
			}
		}

		owner := state.InstalledBy()
		managed := tool.Rules(owner).Update
		if reason := blockedReason(tool, state, action); reason != "" {
			step.FromVersion = state.InstalledVersion
			step.Blocked = reason
			switch action {
			case ActionInstall:
				installs = append(installs, step)
			case ActionUpdate:
				updates = append(updates, step)
			case ActionRemove:
				removals = append(removals, step)
			}
			continue
		}

		switch action {
		case ActionInstall:
			step.ToVersion = state.LatestVersion
			step.Command = tool.InstallCommand()
			installs = append(installs, step)
		case ActionUpdate:
			step.FromVersion = state.InstalledVersion
			step.ToVersion = state.LatestVersion
			step.Command = tool.UpdateCommand()
			if !managed {
				// The backend does not own the discovered binary, so its
				// upgrade-only command would change nothing. Adopt the
				// tool by running the install command instead.
				step.Migrate = true
				step.Command = tool.InstallCommand()
				step.StrayBinaryPath = strayBinaryPath(tool, state)
				step.StrayRemoval = state.RemovalCommand
				step.StrayOwner = owner
			}
			if state.LegacySpec != "" {
				step.Migrate = true
				step.LegacySpec = state.LegacySpec
				if step.Tool.VersionRequest == "" {
					step.Tool.VersionRequest = state.LegacyRequest
				}
				// Show what will run: the configured command says "latest"
				// even when the legacy entry pinned a version.
				if pin := step.Tool.Request(); pin != "latest" {
					step.ToVersion = pin
				}
				step.Command = DefaultInstallCommand(step.Tool) + " && mise unuse --global " + state.LegacySpec
			}
			updates = append(updates, step)
		case ActionRemove:
			step.LegacySpec = state.LegacySpec
			step.FromVersion = state.InstalledVersion
			step.Command = tool.RemoveCommand()
			if state.LegacySpec != "" {
				step.Command = tool.miseRemoveCommand(state.LegacySpec) + " && " + step.Command
			}
			if !managed {
				// The backend's remove command cannot uninstall what it
				// never installed, so remove the copy itself.
				step.RemovePath = state.BinaryPath
				step.Command = removalFor(owner, state.BinaryPath, state.RemovalCommand)
				step.Sudo = step.Sudo || NeedsSudo(step.Command)
			}
			removals = append(removals, step)
		default:
			continue
		}

		if step.RemovePath == "" && tool.Backend.RequiresMise() {
			requiresMise = true
		}
	}

	plan.Installations = sortPlanSteps(installs)
	plan.Updates = sortPlanSteps(updates)
	plan.Removals = sortPlanSteps(removals)

	bootstrapRequested := actions["mise"] == ActionInstall || actions["mise"] == ActionUpdate
	if !miseInstalled && (requiresMise || bootstrapRequested) {
		plan.BootstrapStep = &PlanStep{
			Tool: Tool{
				ID:          "mise",
				Name:        "mise",
				Binary:      "mise",
				CategoryID:  "utilities",
				Backend:     BackendMiseGitHub,
				Package:     "jdx/mise",
				Description: "Development environment tool manager",
			},
			Action:    ActionInstall,
			ToVersion: miseVersion,
			Command:   BootstrapMiseCommand,
		}
	}

	return plan
}

// blockedReason returns why the owner of the installed copy rules an action out,
// or "" when it is allowed.
func blockedReason(tool Tool, state ToolState, action DesiredAction) string {
	if tool.allows(action, state) {
		return ""
	}
	owner := state.InstalledBy()
	detail := state.ProvenanceDetail
	if detail == "" {
		detail = state.BinaryPath
	}
	switch owner {
	case OwnerMiseProject:
		return detail
	case OwnerUnknown:
		return fmt.Sprintf("not installed through %s, so use its original installer: %s", tool.Backend, detail)
	default:
		return fmt.Sprintf("owned by %s, not %s: %s", owner.Label(), tool.Backend, detail)
	}
}

func sortPlanSteps(steps []PlanStep) []PlanStep {
	sort.SliceStable(steps, func(i, j int) bool {
		return backendRank(steps[i].Tool.Backend) < backendRank(steps[j].Tool.Backend)
	})
	return steps
}

func backendRank(backend BackendType) int {
	switch backend {
	case BackendAPT:
		return 0
	case BackendMiseAqua, BackendMiseUbi, BackendMiseGitHub, BackendMiseNPM:
		return 1
	case BackendUV:
		return 2
	case BackendVendor:
		return 3
	case BackendSource:
		return 4
	default:
		return 5
	}
}
