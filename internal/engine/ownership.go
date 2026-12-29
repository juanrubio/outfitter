package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/juanrubio/outfitter/internal/domain"
)

// ownerLookupTimeout bounds the check that runs just before a deletion.
const ownerLookupTimeout = 10 * time.Second

// ownerOf says who installed the copy at path, and describes it for the user.
// It is the only place that decides this, and it looks at the file alone: its
// path, where its links lead (resolved), and the records of package managers.
// What the owner allows is up to domain.Tool.Rules.
func (i *Inspector) ownerOf(
	ctx context.Context, tool domain.Tool, path, resolved string,
) (domain.Owner, string) {
	at := func(text string) string { return fmt.Sprintf("%s (%s)", text, displayPath(i.HomeDir, path)) }
	binary, target := filepath.ToSlash(path), filepath.ToSlash(resolved)
	binDir := filepath.Join(i.HomeDir, ".local", "bin")

	installName := cmp.Or(miseInstallName(target), miseInstallName(binary))
	// npm and pip install below the Node or Python they run on, and mise did
	// not put those files there.
	if (installName == "node" || installName == "python") && installName != tool.Binary {
		installName = ""
	}
	shim := isMiseShim(tool, binary, target)
	switch {
	case (shim || installName != "") && tool.UsesGlobalMise():
		return domain.OwnerMiseProject, fmt.Sprintf("No matching global mise installation (%s)", miseSpec(tool))
	case shim:
		// The shim serves another entry than the catalog's, so upgrading the
		// catalog's entry would not change it.
		return domain.OwnerUnknown, at("External installation")
	case installName != "":
		return domain.OwnerMise, miseDetail(tool)
	}

	// System packages and Homebrew formulas can contain npm's directories, so
	// they come before npm.
	if pkg := i.dpkgOwner(ctx, path, resolved); pkg != "" {
		if name, _, _ := strings.Cut(pkg, ":"); tool.Backend == domain.BackendAPT && name != cleanPackage(tool.Package) {
			// Commands for the tool's own package would not change this copy.
			return domain.OwnerUnknown, fmt.Sprintf("Part of another APT package (%s)", pkg)
		}
		return domain.OwnerAPT, fmt.Sprintf("APT package (%s)", pkg)
	}
	if strings.Contains(target, "/Cellar/") {
		return domain.OwnerHomebrew, at("Installed by Homebrew")
	}

	switch {
	case strings.Contains(binary, "/.bun/") || strings.Contains(target, "/.bun/"):
		return domain.OwnerBun, at("Installed by Bun")
	case strings.Contains(target, npmTreeMarker):
		return domain.OwnerNPM, at("Installed by npm")
	case strings.Contains(target, "uv/tools/"):
		return domain.OwnerUV, fmt.Sprintf("Installed by uv (%s)", displayPath(i.HomeDir, resolved))
	case strings.Contains(target, "/.local/share/outfitter/"):
		return domain.OwnerVendor, fmt.Sprintf("Vendor bundle (%s)", displayPath(i.HomeDir, resolved))
	case i.isVendorBinary(tool, path, resolved):
		return domain.OwnerVendor, at("Vendor binary")
	case tool.Backend == domain.BackendSource && pathWithin(path, binDir):
		return domain.OwnerSource, at("Local source build")
	case strings.Contains(target, "/.nvm/"):
		return domain.OwnerNVM, at("Installed by nvm")
	case strings.Contains(binary, "/.linuxbrew/") || strings.Contains(target, "/.linuxbrew/"):
		return domain.OwnerHomebrew, at("Installed by Homebrew")
	}
	if i.isRegularFile(path, resolved) {
		switch {
		case i.isFromN(path):
			return domain.OwnerN, at("Installed by n")
		case i.isFromPip(path):
			return domain.OwnerPip, at("Installed by pip")
		case i.isLooseFileDir(filepath.Dir(path)):
			return domain.OwnerStandalone, at("External installation")
		}
	}
	return domain.OwnerUnknown, at("External installation")
}

// OwnerOf says who owns the copy at path right now, or "" when it is gone.
// Callers use it to check again before they delete a copy that an earlier scan
// found.
func (i *Inspector) OwnerOf(tool domain.Tool, path string) domain.Owner {
	i = i.withDefaults()
	ctx, cancel := context.WithTimeout(context.Background(), ownerLookupTimeout)
	defer cancel()
	resolved := i.resolveSymlink(path)
	if _, err := i.Stat(path); errors.Is(err, fs.ErrNotExist) && resolved == path {
		return ""
	}
	owner, _ := i.ownerOf(ctx, tool, path, resolved)
	return owner
}

// provenanceOf maps an owner to the coarser label shown to users.
func provenanceOf(tool domain.Tool, owner domain.Owner) domain.Provenance {
	if owner != "" && !tool.Rules(owner).Run {
		return domain.ProvenanceUnverified
	}
	switch owner {
	case "":
		return domain.ProvenanceNone
	case domain.OwnerMise, domain.OwnerAPT, domain.OwnerUV, domain.OwnerVendor, domain.OwnerSource:
		return domain.Provenance(owner)
	default:
		return domain.ProvenanceExternal
	}
}

func miseDetail(tool domain.Tool) string {
	return fmt.Sprintf("Managed by mise (%s:%s)", tool.Backend, cleanPackage(tool.Package))
}

// isMiseShim reports whether a path is a mise shim or a link to one. A shim is
// itself a link to the mise binary, so its links resolve past the shims.
func isMiseShim(tool domain.Tool, path, resolved string) bool {
	path, resolved = filepath.ToSlash(path), filepath.ToSlash(resolved)
	return strings.Contains(path, "mise/shims/") || strings.Contains(resolved, "mise/shims/") ||
		(filepath.Base(resolved) == "mise" && tool.Binary != "mise")
}

// miseInstallName returns the directory below mise/installs that path is in.
func miseInstallName(path string) string {
	_, rest, _ := strings.Cut(filepath.ToSlash(path), "mise/installs/")
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// isVendorBinary reports whether path is where the tool's own installer puts
// the binary: vendor_path from the catalog, or else ~/.local/bin.
func (i *Inspector) isVendorBinary(tool domain.Tool, path, resolved string) bool {
	if tool.Backend != domain.BackendVendor {
		return false
	}
	if native := i.vendorPath(tool); native != "" {
		return path == native || resolved == native || sameResolvedPath(path, native)
	}
	return pathWithin(path, filepath.Join(i.HomeDir, ".local", "bin"))
}

// vendorPath returns the expanded vendor_path of a vendor tool, or "".
func (i *Inspector) vendorPath(tool domain.Tool) string {
	if tool.Backend != domain.BackendVendor {
		return ""
	}
	if rest, ok := strings.CutPrefix(tool.VendorPath, "~/"); ok {
		if i.HomeDir == "" {
			return ""
		}
		return filepath.Join(i.HomeDir, rest)
	}
	return tool.VendorPath
}

// dpkgOwner returns the package that owns a file in a system directory, or "".
func (i *Inspector) dpkgOwner(ctx context.Context, path, resolved string) string {
	if !isSystemPath(path) {
		return ""
	}
	var names []string
	for _, candidate := range slices.Compact([]string{path, resolved}) {
		// On a merged /usr, dpkg may know /usr/bin/x as /bin/x or the other way
		// around.
		other, inUsr := strings.CutPrefix(candidate, "/usr")
		if !inUsr {
			other = "/usr" + candidate
		}
		names = append(names, candidate, other)
	}
	// Each run reads every package's file list, so ask once for all names. The
	// command fails when any name is unknown but still prints the others.
	out, _ := i.Runner.Output(ctx, "dpkg-query", append([]string{"-S"}, names...)...)
	owners := make(map[string]string)
	for line := range strings.Lines(string(out)) {
		pkg, file, found := strings.Cut(strings.TrimSpace(line), ": ")
		if found && !strings.HasPrefix(pkg, "diversion ") {
			owners[file] = pkg
		}
	}
	for _, name := range names {
		if pkg := owners[name]; pkg != "" {
			return pkg
		}
	}
	return ""
}

// isRegularFile reports whether path is a regular file and not a link.
func (i *Inspector) isRegularFile(path, resolved string) bool {
	if path == "" || path != resolved {
		return false
	}
	info, err := i.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// isLooseFileDir reports whether dir is one where people put single binaries
// themselves. A regular file there that no manager claims is standalone.
func (i *Inspector) isLooseFileDir(dir string) bool {
	if dir == "/usr/local/bin" {
		return true
	}
	if i.HomeDir == "" {
		return false
	}
	for _, own := range []string{".local/bin", "bin", "go/bin"} {
		if dir == filepath.Join(i.HomeDir, own) {
			return true
		}
	}
	return false
}

// isFromN recognizes the Node version manager n, which copies the binary to
// <prefix>/bin and keeps the versions in <prefix>/n/versions.
func (i *Inspector) isFromN(path string) bool {
	prefix, name := filepath.Dir(filepath.Dir(path)), filepath.Base(path)
	_, err := i.Stat(filepath.Join(prefix, "n", "versions", name))
	return err == nil
}

// isFromPip looks the file up in the RECORD that pip keeps for every package.
func (i *Inspector) isFromPip(path string) bool {
	prefix, name := filepath.Dir(filepath.Dir(path)), filepath.Base(path)
	for _, packages := range []string{"site-packages", "dist-packages"} {
		records, err := i.Glob(filepath.Join(prefix, "lib", "python*", packages, "*.dist-info", "RECORD"))
		if err != nil {
			continue
		}
		for _, record := range records {
			data, err := i.ReadFile(record)
			if err == nil && strings.Contains("\n"+string(data), "\n../../../bin/"+name+",") {
				return true
			}
		}
	}
	return false
}
