package domain

import (
	"maps"
	"slices"
)

// Owner says who installed a copy of a program. It alone decides what Outfitter
// may do with that copy. The rule is written down in section 3.4 of
// docs/specs/product.md, and a test compares it with the table below.
type Owner string

// Known owners. The empty value means that no copy was found.
const (
	OwnerMise        Owner = "mise"
	OwnerMiseProject Owner = "mise-project"
	OwnerAPT         Owner = "apt"
	OwnerUV          Owner = "uv"
	OwnerVendor      Owner = "vendor"
	OwnerSource      Owner = "source"
	OwnerNPM         Owner = "npm"
	OwnerBun         Owner = "bun"
	OwnerPip         Owner = "pip"
	OwnerHomebrew    Owner = "homebrew"
	OwnerNVM         Owner = "nvm"
	OwnerN           Owner = "n"
	OwnerStandalone  Owner = "standalone"
	OwnerUnknown     Owner = "unknown"
)

// Rules lists what Outfitter may do with one copy of a program.
type Rules struct {
	Run     bool // start it to read its version
	Compare bool // look up the latest version, so it can count as outdated
	Update  bool // update it in place with the backend's command
	Adopt   bool // install the managed copy beside it
	Remove  bool // delete it when the user removes the tool
	CleanUp bool // offer to delete it when it hides the managed copy
}

// foreignRules applies to copies the tool's own backend doesn't manage. An
// owner that is missing here gets the zero value, so nothing is allowed.
var foreignRules = map[Owner]Rules{
	OwnerMise:        {Run: true, Compare: true, Adopt: true},
	OwnerAPT:         {Run: true, Compare: true, Adopt: true},
	OwnerUV:          {Run: true, Compare: true, Adopt: true},
	OwnerVendor:      {Run: true, Compare: true, Adopt: true},
	OwnerSource:      {Run: true, Compare: true, Adopt: true},
	OwnerNPM:         {Run: true, Compare: true, Adopt: true, Remove: true, CleanUp: true},
	OwnerBun:         {Run: true, Compare: true, Adopt: true},
	OwnerPip:         {Run: true, Compare: true, Adopt: true},
	OwnerHomebrew:    {Run: true, Compare: true, Adopt: true},
	OwnerNVM:         {Run: true, Compare: true, Adopt: true},
	OwnerN:           {Run: true, Compare: true, Adopt: true},
	OwnerStandalone:  {Run: true, Compare: true, Adopt: true, Remove: true, CleanUp: true},
	OwnerUnknown:     {Run: true, Compare: true, Adopt: true},
	OwnerMiseProject: {},
}

// Owners returns every known owner in a stable order.
func Owners() []Owner {
	return slices.Sorted(maps.Keys(foreignRules))
}

// Label names the owner in a sentence such as "owned by APT".
func (o Owner) Label() string {
	switch o {
	case OwnerAPT:
		return "APT"
	case OwnerBun:
		return "Bun"
	case OwnerHomebrew:
		return "Homebrew"
	case OwnerMiseProject:
		return "a project's mise config"
	case OwnerVendor:
		return "its own installer"
	case OwnerSource:
		return "a local source build"
	case OwnerStandalone:
		return "nobody"
	case OwnerUnknown, "":
		return "another manager"
	default:
		return string(o)
	}
}

// Owner returns the owner of the copies this backend installs.
func (b BackendType) Owner() Owner {
	switch b {
	case BackendMiseAqua, BackendMiseUbi, BackendMiseGitHub, BackendMiseNPM:
		return OwnerMise
	case BackendUV:
		return OwnerUV
	case BackendAPT:
		return OwnerAPT
	case BackendVendor:
		return OwnerVendor
	case BackendSource:
		return OwnerSource
	default:
		return ""
	}
}

// Manages reports whether the tool's backend owns a copy, so that the backend's
// own commands update and remove it. No recorded owner counts as managed, which
// keeps a state built without discovery on those commands.
func (t Tool) Manages(owner Owner) bool {
	return owner == "" || owner == t.Backend.Owner()
}

// NeedsExactMiseEntry reports whether only the exact entry for the tool in the
// global mise config counts, and other managers' copies must be left alone.
func (t Tool) NeedsExactMiseEntry() bool {
	return t.GlobalOnly && t.Backend.Owner() == OwnerMise
}

// UsesGlobalMise reports whether only the global mise config can manage the
// tool, so a project's mise config never counts.
func (t Tool) UsesGlobalMise() bool {
	return t.Runtime || t.NeedsExactMiseEntry()
}

// Rules returns what Outfitter may do with a copy of the tool.
func (t Tool) Rules(owner Owner) Rules {
	if t.Manages(owner) {
		return Rules{Run: true, Compare: true, Update: true, Remove: true}
	}
	rules := foreignRules[owner]
	switch {
	case t.Runtime:
		// Other programs depend on a runtime, so it stays with whoever
		// installed it. Only a loose file that hides the managed one may go.
		return Rules{Run: rules.Run, CleanUp: owner == OwnerStandalone}
	case t.NeedsExactMiseEntry() && owner != OwnerStandalone:
		return Rules{}
	default:
		return rules
	}
}

// allows reports whether the owner of the installed copy permits an action.
func (t Tool) allows(action DesiredAction, state ToolState) bool {
	owner := state.InstalledBy()
	rules := t.Rules(owner)
	if rules.Update {
		return true
	}
	switch action {
	case ActionInstall:
		// Tools that need a runtime install it next to any other copy, so an
		// explicit install may do the same.
		return rules.Adopt || t.Runtime
	case ActionUpdate:
		return rules.Adopt
	case ActionRemove:
		return rules.Remove && removalFor(owner, state.BinaryPath, state.RemovalCommand) != ""
	default:
		return false
	}
}

// InstalledBy returns the owner of the installed copy. A state cached before
// owners were recorded only has a provenance; whatever that leaves open counts
// as unknown, so that nothing is deleted until the tool is inspected again.
func (s ToolState) InstalledBy() Owner {
	if s.Owner != "" {
		return s.Owner
	}
	switch s.Provenance {
	case ProvenanceMise, ProvenanceAPT, ProvenanceUV, ProvenanceVendor, ProvenanceSource:
		return Owner(s.Provenance)
	case ProvenanceExternal, ProvenanceUnverified:
		return OwnerUnknown
	default:
		return ""
	}
}

// removalFor returns the command that removes a copy the way its owner does, or
// "" when there is none. discovered is the command found with the copy.
func removalFor(owner Owner, path, discovered string) string {
	if discovered != "" {
		return discovered
	}
	// Deleting the link would leave the npm package behind.
	if owner == OwnerNPM {
		return ""
	}
	return RemovalCommand(path)
}

// ShadowRemovalCommand returns the shell command that deletes the shadowing
// copy, or "" when there is none or Outfitter may not delete it.
func (s ToolState) ShadowRemovalCommand(tool Tool) string {
	if s.ShadowedBy == "" || !tool.Rules(s.ShadowOwner).CleanUp {
		return ""
	}
	return removalFor(s.ShadowOwner, s.ShadowedBy, s.RemovalCommand)
}

// ShadowRemovable reports whether Outfitter may offer to delete the copy.
func (s ToolState) ShadowRemovable(tool Tool) bool {
	return s.ShadowRemovalCommand(tool) != ""
}

// ShadowAdvice says what to do about the shadowing copy: the command that
// removes it, or who owns it when Outfitter must leave it alone.
func (s ToolState) ShadowAdvice(tool Tool) string {
	if command := s.ShadowRemovalCommand(tool); command != "" {
		return "remove: $ " + command
	}
	return keepAdvice(s.ShadowOwner)
}

func keepAdvice(owner Owner) string {
	return "owned by " + owner.Label() + ", so Outfitter won't remove it"
}

// StrayRemovalCommand returns the shell command that deletes the old copy an
// adoption leaves behind, or "" when there is none or it must stay.
func (s PlanStep) StrayRemovalCommand() string {
	if s.StrayBinaryPath == "" || !s.Tool.Rules(s.StrayOwner).CleanUp {
		return ""
	}
	return removalFor(s.StrayOwner, s.StrayBinaryPath, s.StrayRemoval)
}

// StrayRemovable reports whether the old copy may be deleted after the step.
func (s PlanStep) StrayRemovable() bool {
	return s.StrayRemovalCommand() != ""
}

// StrayAdvice says what happens to the old copy an adoption leaves behind:
// label and the command that removes it, or why it stays.
func (s PlanStep) StrayAdvice(label string) string {
	if command := s.StrayRemovalCommand(); command != "" {
		return label + "$ " + command
	}
	return keepAdvice(s.StrayOwner)
}
