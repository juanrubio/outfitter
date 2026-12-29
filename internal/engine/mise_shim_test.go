package engine

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

// standInMise behaves like mise 2026.10 when it is started through a shim: it
// installs a missing version first, unless the environment says not to, and
// then it fails with the error in the file "error".
const standInMise = `#!/bin/sh
home='HOME'
case "${0##*/}" in
mise) echo '{}'; exit ;;
esac
if [ -e "$home/has-version" ]; then
	echo "${0##*/} 1.0.0"
elif [ "$MISE_NOT_FOUND_AUTO_INSTALL" = false ]; then
	cat "$home/error" >&2
	exit 1
else
	touch "$home/installed-by-mise"
	echo "${0##*/} 9.9.9"
fi
`

// What mise prints when a shim fails. The wording depends on the user's settings.
const (
	missingError   = "mise ERROR Tool not installed for shim: x\nMissing tool version: cargo:x@9.9.9\nmise ERROR Version: 2026.10.15 linux-x64\n"
	missingVerbose = "Error: \n   0: \x1b[91mTool not installed for shim: x\n      Missing tool version: cargo:x@9.9.9\x1b[0m\n"
	missingColored = "\x1b[31mmise\x1b[0m \x1b[31mERROR\x1b[0m Tool not installed for shim: x\nMissing tool version: cargo:x@9.9.9\n"
	untrustedError = "mise ERROR Config files in ~/x/mise.toml are not trusted.\nmise ERROR Version: 2026.10.15 linux-x64\n"
	otherError     = "Error: \n   0: error parsing config file\nVersion:\n   2026.10.15 linux-x64\n"
)

// localRunner starts real programs, but answers for dpkg itself, so the
// packages on the machine that runs the test don't matter.
type localRunner struct{ dpkgVersion string }

func (localRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return ExecRunner{}.Run(ctx, name, args...)
}

func (r localRunner) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "dpkg-query" {
		if r.dpkgVersion != "" && args[0] == "-W" {
			return []byte(r.dpkgVersion), nil
		}
		return nil, errors.New("exit status 1")
	}
	return ExecRunner{}.Output(ctx, name, args...)
}

// TestReadingNeverMakesMiseInstall covers every way in which reading the state
// can start a mise shim.
func TestReadingNeverMakesMiseInstall(t *testing.T) {
	dust := testTool("dust", "dust", domain.BackendMiseAqua, "bootandy/dust")
	gh := testTool("gh", "gh", domain.BackendAPT, "gh")
	codex := testTool("codex", "codex", domain.BackendMiseNPM, "@openai/codex")

	for _, test := range []struct {
		name       string
		tool       domain.Tool
		viaNode    bool   // the tool is a script, and its node is the shim
		failure    string // what mise prints; default missingError
		dpkg       string // the version of the APT package
		hasVersion bool
		want       string // the reported version
		shadow     string // the reported version of a copy that hides it
	}{
		{name: "the shim of another mise entry", tool: dust},
		{name: "the same with its version installed", tool: dust, hasVersion: true, want: "1.0.0"},
		{name: "a shim that fails for another reason", tool: dust, failure: otherError},
		{name: "a shim that hides an APT package", tool: gh, dpkg: "2.0.0", want: "2.0.0"},
		{name: "the same with its version installed", tool: gh, dpkg: "2.0.0", hasVersion: true, want: "2.0.0", shadow: "1.0.0"},
		{name: "an npm program that runs on a node shim", tool: codex, viaNode: true},
		{name: "the same in verbose mode", tool: codex, viaNode: true, failure: missingVerbose},
		{name: "the same with forced colors", tool: codex, viaNode: true, failure: missingColored},
		{name: "the same in a project that mise doesn't trust", tool: codex, viaNode: true, failure: untrustedError},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			failure := cmp.Or(test.failure, missingError)
			var onPath string
			if test.viaNode {
				node := installStandInMise(t, home, "node", failure)
				onPath = filepath.Join(home, ".nvm/versions/node/v24/bin", test.tool.Binary)
				writeTestFile(t, onPath, "#!/bin/sh\nexec '"+node+"' --version\n", 0o755)
			} else {
				onPath = installStandInMise(t, home, test.tool.Binary, failure)
			}
			if test.hasVersion {
				writeTestFile(t, filepath.Join(home, "has-version"), "", 0o644)
			}
			inspector := &Inspector{
				HomeDir:  home,
				Runner:   localRunner{dpkgVersion: test.dpkg},
				Getenv:   func(string) string { return "" },
				LookPath: lookPathFromMap(map[string]string{test.tool.Binary: onPath}),
			}

			state := inspector.InspectLocal(context.Background(), testCatalog(test.tool))[test.tool.ID]

			assertNothingInstalled(t, home)
			if state.InstalledVersion != test.want {
				t.Errorf("installed version = %q, want %q", state.InstalledVersion, test.want)
			}
			if state.ShadowVersion != test.shadow {
				t.Errorf("hidden by version %q, want %q", state.ShadowVersion, test.shadow)
			}
		})
	}

	t.Run("the GitHub token from a gh shim", func(t *testing.T) {
		home := t.TempDir()
		shim := installStandInMise(t, home, "gh", missingError)
		t.Setenv("PATH", filepath.Dir(shim)+string(os.PathListSeparator)+os.Getenv("PATH"))
		cat := testCatalog(gh)
		cat.Settings.GitHubTokenFromGH = true

		if token := NewInspector(home).githubToken(context.Background(), cat); token != "" {
			t.Errorf("token = %q, want none", token)
		}
		assertNothingInstalled(t, home)
	})
}

// installStandInMise writes the stand-in below home with a shim that links to
// it, as mise does, and returns the path of the shim. The user's own setting
// asks mise to install, which must not matter.
func installStandInMise(t *testing.T, home, binary, failure string) string {
	t.Helper()
	t.Setenv("MISE_NOT_FOUND_AUTO_INSTALL", "true")
	writeTestFile(t, filepath.Join(home, "error"), failure, 0o644)
	mise := filepath.Join(home, ".local", "bin", "mise")
	writeTestFile(t, mise, strings.ReplaceAll(standInMise, "HOME", home), 0o755)
	shim := filepath.Join(home, ".local", "share", "mise", "shims", binary)
	symlinkOrFatal(t, mise, shim)
	return shim
}

func assertNothingInstalled(t *testing.T, home string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(home, "installed-by-mise")); err == nil {
		t.Error("mise installed a tool")
	}
}
