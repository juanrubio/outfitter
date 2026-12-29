package engine

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/juanrubio/outfitter/internal/domain"
)

// detectShadow records another copy that comes first on PATH and hides the
// managed installation, when the two versions differ.
func (i *Inspector) detectShadow(
	ctx context.Context,
	tool domain.Tool,
	state *domain.ToolState,
	foundOnPath, miseManaged bool,
	installPath, resolvedPath string,
) {
	if !foundOnPath || state.InstalledVersion == "" || (!miseManaged && state.Provenance != domain.ProvenanceAPT) {
		return
	}
	if miseManaged && isOwnMiseCopy(tool, installPath, state.BinaryPath, resolvedPath) {
		return
	}
	if state.Provenance == domain.ProvenanceAPT {
		switch filepath.Dir(state.BinaryPath) {
		case "/usr/bin", "/bin", "/usr/sbin", "/sbin":
			return
		}
	}
	probe := NormalizeVersion(i.binaryVersion(ctx, tool, state.BinaryPath))
	if probe != "" && probe != state.InstalledVersion {
		state.ShadowedBy = state.BinaryPath
		state.ShadowVersion = probe
		if tool.RequiresGlobalMiseOwnership() {
			state.ShadowOwner = i.shadowOwner(state.BinaryPath, resolvedPath)
		}
	}
}

// isOwnMiseCopy reports whether the binary on PATH is the copy mise manages: a
// shim, a link to one, or a file in the tool's own install directory.
func isOwnMiseCopy(tool domain.Tool, installPath, binaryPath, resolvedPath string) bool {
	resolved := filepath.ToSlash(resolvedPath)
	// A shim is itself a link to the mise binary, so a link to a shim resolves
	// past the shims directory.
	if strings.Contains(filepath.ToSlash(binaryPath), "mise/shims/") ||
		strings.Contains(resolved, "mise/shims/") || filepath.Base(resolved) == "mise" {
		return true
	}
	if !strings.Contains(resolved, "mise/installs/") {
		return false
	}
	// npm under mise's Node, or pip under its Python, also installs below
	// mise/installs, but in the directory of the runtime.
	own := miseInstallName(installPath)
	return !tool.RequiresGlobalMiseOwnership() || own == "" || own == miseInstallName(resolvedPath)
}

// miseInstallName returns the directory below mise/installs that path is in.
func miseInstallName(path string) string {
	_, rest, _ := strings.Cut(filepath.ToSlash(path), "mise/installs/")
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// ShadowOwner names the manager that owns the copy at path right now, or
// returns "" when nothing does. Callers use it to check again before deleting.
func (i *Inspector) ShadowOwner(path string) string {
	i = i.withDefaults()
	return i.shadowOwner(path, i.resolveSymlink(path))
}

// shadowOwner names the manager that owns a shadowing copy, or returns "" for
// a standalone file that nothing else manages. A copy whose manager cannot be
// identified still counts as owned, so it is never offered for removal.
func (i *Inspector) shadowOwner(binaryPath, resolvedPath string) string {
	if i.isStandaloneBinary(binaryPath, resolvedPath) {
		return i.fileOwner(binaryPath)
	}
	binary, resolved := filepath.ToSlash(binaryPath), filepath.ToSlash(resolvedPath)
	switch {
	case strings.Contains(binary, "/.bun/") || strings.Contains(resolved, "/.bun/"):
		return "Bun"
	case strings.Contains(resolved, "/node_modules/"):
		return "npm"
	case strings.Contains(resolved, "/.nvm/"):
		return "nvm"
	case isSystemPath(binaryPath):
		return "APT"
	default:
		return "another manager"
	}
}

// fileOwner recognizes managers that leave a regular file in <prefix>/bin: the
// Node version manager n, and pip, which lists the files of every package in
// its RECORD. It returns "" when neither knows the file.
func (i *Inspector) fileOwner(path string) string {
	prefix, name := filepath.Dir(filepath.Dir(path)), filepath.Base(path)
	if _, err := i.Stat(filepath.Join(prefix, "n", "versions", name)); err == nil {
		return "n"
	}
	for _, packages := range []string{"site-packages", "dist-packages"} {
		records, err := i.Glob(filepath.Join(prefix, "lib", "python*", packages, "*.dist-info", "RECORD"))
		if err != nil {
			continue
		}
		for _, record := range records {
			data, err := i.ReadFile(record)
			if err == nil && strings.Contains("\n"+string(data), "\n../../../bin/"+name+",") {
				return "pip"
			}
		}
	}
	return ""
}
