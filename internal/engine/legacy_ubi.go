package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/juanrubio/outfitter/internal/domain"
	"github.com/pelletier/go-toml/v2"
)

// legacyRepos maps registry short names to the repository an earlier catalog
// installed them from.
var legacyRepos = map[string]string{"broot": "canop/broot"}

type legacyUbi struct {
	spec    string
	request string
}

// readLegacyUbi lists "ubi:" tools in the global mise config, keyed by
// lower-case owner/repo. The config is read directly because mise 2026.12 and
// later leaves these entries out of "mise ls".
func (i *Inspector) readLegacyUbi() map[string]legacyUbi {
	found := make(map[string]legacyUbi)
	path := i.Getenv("MISE_GLOBAL_CONFIG_FILE")
	if path == "" {
		dir := i.Getenv("MISE_CONFIG_DIR")
		if dir == "" {
			base := i.Getenv("XDG_CONFIG_HOME")
			if base == "" {
				base = filepath.Join(i.HomeDir, ".config")
			}
			dir = filepath.Join(base, "mise")
		}
		path = filepath.Join(dir, "config.toml")
	}
	data, err := i.ReadFile(path)
	if err != nil {
		return found
	}
	var config struct {
		Tools map[string]any `toml:"tools"`
	}
	// An unparsable config is mise's to report; there is nothing to migrate.
	if err := toml.Unmarshal(data, &config); err != nil {
		return found
	}
	for key, value := range config.Tools {
		repo, ok := strings.CutPrefix(key, "ubi:")
		if !ok {
			continue
		}
		repo, _, _ = strings.Cut(repo, "[")
		request, _ := value.(string)
		if table, isTable := value.(map[string]any); isTable {
			request, _ = table["version"].(string)
		}
		found[strings.ToLower(repo)] = legacyUbi{spec: "ubi:" + repo, request: request}
	}
	return found
}

func (i *Inspector) applyLegacyUbi(
	ctx context.Context,
	tool domain.Tool,
	state domain.ToolState,
	legacy map[string]legacyUbi,
) domain.ToolState {
	if tool.Backend != domain.BackendMiseGitHub {
		return state
	}
	repo := strings.ToLower(cleanPackage(tool.Package))
	if old, ok := legacyRepos[repo]; ok {
		repo = old
	}
	entry, ok := legacy[repo]
	if !ok {
		return state
	}
	// A dead shim prints mise's own version in its error, so never trust it.
	resolved := filepath.ToSlash(i.resolveSymlink(state.BinaryPath))
	deadShim := state.Provenance != domain.ProvenanceNone &&
		(strings.Contains(filepath.ToSlash(state.BinaryPath), "mise/shims/") || filepath.Base(resolved) == "mise")
	// Any other binary belongs to whoever put it there.
	if state.BinaryPath != "" && !deadShim && !isMisePath(state.BinaryPath, resolved) {
		return state
	}
	if deadShim || state.InstalledVersion == "" {
		// The old shim no longer runs, so ask the installed binary itself.
		dataDir := i.Getenv("MISE_DATA_DIR")
		if dataDir == "" {
			base := i.Getenv("XDG_DATA_HOME")
			if base == "" {
				base = filepath.Join(i.HomeDir, ".local", "share")
			}
			dataDir = filepath.Join(base, "mise")
		}
		slug := strings.ReplaceAll(repo, "/", "-")
		binary := filepath.Join(dataDir, "installs", "ubi-"+slug, "latest", tool.Binary)
		version := NormalizeVersion(i.binaryVersion(ctx, tool, binary))
		if version == "" {
			if deadShim {
				state.InstalledVersion = ""
			}
			return state
		}
		state.InstalledVersion = version
		state.BinaryPath = binary
	}
	state.Provenance = domain.ProvenanceMise
	state.ProvenanceDetail = fmt.Sprintf("Legacy %s install; update moves it to github:", entry.spec)
	state.LegacySpec = entry.spec
	state.LegacyRequest = entry.request
	return state
}
