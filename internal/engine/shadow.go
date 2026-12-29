package engine

import (
	"context"
	"path/filepath"

	"github.com/juanrubio/outfitter/internal/domain"
)

// detectShadow records another copy that comes first on PATH and hides the
// managed installation, when the two versions differ.
func (i *Inspector) detectShadow(
	ctx context.Context,
	tool domain.Tool,
	state *domain.ToolState,
	installPath, resolvedPath string,
) {
	if state.InstalledVersion == "" {
		return
	}
	switch state.Owner {
	case domain.OwnerMise:
		if isOwnMiseCopy(tool, installPath, state.BinaryPath, resolvedPath) {
			return
		}
	case domain.OwnerAPT:
		switch filepath.Dir(state.BinaryPath) {
		case "/usr/bin", "/bin", "/usr/sbin", "/sbin":
			return
		}
	default:
		return
	}
	probe := NormalizeVersion(i.binaryVersion(ctx, tool, state.BinaryPath))
	if probe != "" && probe != state.InstalledVersion {
		state.ShadowedBy = state.BinaryPath
		state.ShadowVersion = probe
		state.ShadowOwner, _ = i.ownerOf(ctx, tool, state.BinaryPath, resolvedPath)
	}
}

// isOwnMiseCopy reports whether the binary on PATH is the copy mise manages: a
// shim, a link to one, or a file in the tool's own install directory. npm under
// mise's Node, or pip under its Python, also installs below mise/installs, but
// in the directory of the runtime.
func isOwnMiseCopy(tool domain.Tool, installPath, binaryPath, resolvedPath string) bool {
	if isMiseShim(tool, binaryPath, resolvedPath) {
		return true
	}
	name := miseInstallName(resolvedPath)
	own := miseInstallName(installPath)
	return name != "" && (own == "" || own == name)
}
