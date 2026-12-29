package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/juanrubio/outfitter/internal/domain"
)

// Indirections so tests can exercise the sudo fallback without root.
var (
	removeFile     = os.Remove
	sudoRemoveFile = func(path string) error {
		return exec.Command("sudo", "rm", "--", path).Run() //nolint:gosec // path comes from discovered tool state, shown to the user before confirming
	}
	runNPM = func(command []string) error {
		return exec.Command(command[0], command[1:]...).Run() //nolint:gosec // npm path, prefix, and package are derived from the discovered install layout
	}
)

// npmTreeMarker is in the path of every file that npm installed globally.
const npmTreeMarker = "/lib/node_modules/"

// npmGlobalInstall reports whether resolvedPath lives under an npm
// global tree (lib/node_modules), returning the sibling npm executable,
// the tree's prefix (the directory containing lib/), and the package
// name. Deleting such a binary with rm would orphan the package; npm
// uninstall removes both. The prefix must travel with the command: an
// npm shim derives its global prefix from whichever node the
// environment resolves, so unpinned uninstalls can silently target a
// different tree and still exit 0.
func npmGlobalInstall(binaryPath, resolvedPath string) (npmPath, prefix, pkg string, ok bool) {
	slashResolved := filepath.ToSlash(resolvedPath)
	idx := strings.Index(slashResolved, npmTreeMarker)
	if idx < 0 {
		return "", "", "", false
	}
	parts := strings.Split(slashResolved[idx+len(npmTreeMarker):], "/")
	if len(parts) == 0 || parts[0] == "" {
		return "", "", "", false
	}
	if strings.HasPrefix(parts[0], "@") {
		if len(parts) < 2 || parts[1] == "" {
			return "", "", "", false
		}
		pkg = parts[0] + "/" + parts[1]
	} else {
		pkg = parts[0]
	}
	prefix = filepath.Clean(filepath.FromSlash(slashResolved[:idx]))
	return filepath.Join(filepath.Dir(binaryPath), "npm"), prefix, pkg, true
}

// npmRemovalCommand returns the npm command that uninstalls the package behind
// binaryPath, or "" when npm did not install it or that npm is gone.
//
// Root never runs npm for us: npm starts whichever Node comes first on PATH and
// reads several config files, and others may be able to change those. When the
// user can't change npm's directories the command is "" too, and hint is what
// the user can run.
func npmRemovalCommand(
	binaryPath, resolvedPath string,
	stat func(string) (os.FileInfo, error),
	writable func(string) bool,
) (command, hint string) {
	npmPath, prefix, pkg, ok := npmGlobalInstall(binaryPath, resolvedPath)
	if !ok {
		return "", ""
	}
	if _, err := stat(npmPath); err != nil {
		return "", ""
	}
	args := npmUninstallArgs(npmPath, prefix, pkg)
	for index, arg := range args {
		args[index] = domain.ShellQuotePath(arg)
	}
	command = strings.Join(args, " ")
	if !writable(filepath.Dir(binaryPath)) || !writable(filepath.Join(prefix, "lib", "node_modules")) {
		return "", "sudo " + command
	}
	return command, ""
}

// npmUninstallArgs is the command that uninstalls a package. The user sees the
// same one that runs.
func npmUninstallArgs(npmPath, prefix, pkg string) []string {
	return []string{npmPath, "uninstall", "-g", "--prefix", prefix, pkg}
}

// writable reports whether this process may change what is in a directory.
func writable(dir string) bool {
	const writeAccess = 2 // W_OK
	return syscall.Access(dir, writeAccess) == nil
}

// resolvePathLinks follows symlinks from path as far as possible.
func resolvePathLinks(path string) string {
	current := path
	for depth := 0; depth < 8; depth++ {
		target, err := os.Readlink(current)
		if err != nil || strings.TrimSpace(target) == "" {
			return current
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(current), target)
		}
		current = filepath.Clean(target)
	}
	return current
}

// RemoveShadowedBinaries removes each path, through npm when npm installed it.
// Any other file is deleted, with sudo when a plain remove is denied. Missing
// files count as removed. It returns the paths that are gone and a joined error
// for the rest. Callers pass only paths whose owner allows it, and verify sudo
// credentials first when any path needs them.
func RemoveShadowedBinaries(paths []string) (removed []string, err error) {
	var failures []error
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if npmPath, prefix, pkg, ok := npmGlobalInstall(path, resolvePathLinks(path)); ok {
			// npm owns the file, so it is never deleted directly: that would
			// leave the package behind.
			if err := runNPM(npmUninstallArgs(npmPath, prefix, pkg)); err != nil {
				failures = append(failures, fmt.Errorf("%s: npm uninstall %s: %w", path, pkg, err))
			} else if _, statErr := os.Lstat(path); statErr == nil {
				// npm exits 0 when it finds nothing in the prefix.
				failures = append(failures, fmt.Errorf("%s: npm uninstall %s left it in place", path, pkg))
			} else {
				removed = append(removed, path)
			}
			continue
		}
		removeErr := removeFile(path)
		switch {
		case removeErr == nil || errors.Is(removeErr, fs.ErrNotExist):
			removed = append(removed, path)
		case errors.Is(removeErr, fs.ErrPermission):
			if sudoErr := sudoRemoveFile(path); sudoErr != nil {
				failures = append(failures, fmt.Errorf("%s: %w", path, sudoErr))
			} else {
				removed = append(removed, path)
			}
		default:
			failures = append(failures, fmt.Errorf("%s: %w", path, removeErr))
		}
	}
	return removed, errors.Join(failures...)
}
