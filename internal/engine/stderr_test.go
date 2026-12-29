package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

// warningMise answers like mise 2026.12 with a "ubi:" entry in its config: it
// prints a warning on stderr with every answer.
const warningMise = `#!/bin/sh
echo 'mise WARN  ubi:owner/old: the ubi backend was removed from mise. Use github:owner/old' >&2
entry='[{"version":"1.0.0","install_path":"HOME/installs/tool/1.0.0","installed":true,"active":true}]'
case "$*" in
'ls --installed --json') echo "{\"github:owner/tool\":$entry}" ;;
'ls --global --json --cd /') echo "{\"node\":$entry}" ;;
'ls --prunable --json') echo '{}' ;;
'latest github:owner/tool') echo 1.1.0 ;;
'which outfitter') echo 'HOME/outfitter' ;;
esac
`

// TestWarningsOnStderr uses real programs, because only ExecRunner knows the
// difference between what a program answers and what it says beside that. It
// isn't parallel: a script can't be started while another test's new process
// still has it open for writing.
func TestWarningsOnStderr(t *testing.T) {
	home := t.TempDir()
	mise := filepath.Join(home, ".local", "bin", "mise")
	writeTestFile(t, mise, strings.ReplaceAll(warningMise, "HOME", home), 0o755)
	offline := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(offline.Close)
	inspector := &Inspector{
		HomeDir:          home,
		Runner:           localRunner{},
		Getenv:           func(string) string { return "" },
		LookPath:         lookPathFromMap(map[string]string{"mise": mise}),
		GitHubAPIBaseURL: offline.URL,
	}

	t.Run("mise tools", func(t *testing.T) {
		tool, node := testTool("tool", "tool", domain.BackendMiseGitHub, "owner/tool"), runtimeTestTool()
		cat := testCatalog(tool, node)

		states := inspector.InspectUpstream(t.Context(), cat, inspector.InspectLocal(t.Context(), cat), nil)

		for _, id := range []string{tool.ID, node.ID} {
			if state := states[id]; state.InstalledVersion != "1.0.0" || state.Owner != domain.OwnerMise {
				t.Errorf("%s: version %q, owner %q, want 1.0.0 from mise", id, state.InstalledVersion, state.Owner)
			}
		}
		if got := states[tool.ID].LatestVersion; got != "1.1.0" {
			t.Errorf("latest version = %q, want 1.1.0", got)
		}
	})

	t.Run("a self-update through mise", func(t *testing.T) {
		writeTestFile(t, filepath.Join(home, "outfitter"), "#!/bin/sh\necho 'outfitter 9.9.9'\n", 0o755)
		updater := &SelfUpdater{HomeDir: home, Runner: ExecRunner{}, LookPath: inspector.LookPath}
		if err := updater.updateViaMise(t.Context(), SelfState{LatestVersion: "9.9.9"}); err != nil {
			t.Error(err)
		}
	})

	for name, script := range map[string]string{
		"a program that prints its version there":  "echo 'program 2.3.4' >&2",
		"a warning that names another version":     "echo 'warning: made for 1.0.0' >&2; echo 'program 2.3.4'",
		"a program that prints its version, fails": "echo 'program 2.3.4'; exit 1",
	} {
		t.Run(name, func(t *testing.T) {
			program := filepath.Join(home, "program")
			writeTestFile(t, program, "#!/bin/sh\n"+script+"\n", 0o755)
			tool := testTool("program", "program", domain.BackendMiseGitHub, "owner/program")
			if got := inspector.withDefaults().binaryVersion(t.Context(), tool, program); got != "2.3.4" {
				t.Errorf("version = %q, want 2.3.4", got)
			}
		})
	}
}

// A notice must never be sent to GitHub as the token.
func TestGitHubTokenIgnoresNotices(t *testing.T) {
	bin := t.TempDir()
	writeTestFile(t, filepath.Join(bin, "gh"), "#!/bin/sh\necho 'A new release of gh is available' >&2\necho from-gh\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cat := testCatalog(testTool("gh", "gh", domain.BackendAPT, "gh"))
	cat.Settings.GitHubTokenFromGH = true

	if got := NewInspector(t.TempDir()).githubToken(context.Background(), cat); got != "from-gh" {
		t.Errorf("token = %q, want from-gh", got)
	}
}
