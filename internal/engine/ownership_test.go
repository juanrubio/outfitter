package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

// offline fails every HTTP request, so no test can reach a real registry.
type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("tests are offline")
}

// host describes a machine with one copy of a tool. HOME in any value stands
// for the home directory. Nothing is read from the real machine.
type host struct {
	path      string            // the copy first on PATH
	link      string            // where it links to; empty for a regular file
	files     map[string]string // other files, by path
	global    string            // mise ls --global
	installed string            // mise ls --installed
	deadShim  bool              // running the copy fails, as a shim without a version does
	dpkgFiles []string          // paths that dpkg knows
	readOnly  bool              // the user can change nothing outside HOME
	version   string            // what running any copy prints; default 1.0.0
}

// inspect returns the tool's state on the host after the local and the
// upstream check, where 2.0.0 is the latest version, and the paths that ran.
func (h host) inspect(t *testing.T, tool domain.Tool) (domain.ToolState, []string) {
	t.Helper()
	home := t.TempDir()
	expand := func(s string) string { return strings.ReplaceAll(s, "HOME", home) }
	path, link := expand(h.path), expand(h.link)
	files := map[string]string{}
	for name, content := range h.files {
		files[expand(name)] = content
	}
	if path != "" {
		files[path] = ""
	}
	if link != "" {
		files[link] = ""
	}
	regular := filepath.Join(home, "regular")
	writeTestFile(t, regular, "binary", 0o755)
	version := h.version
	if version == "" {
		version = "1.0.0"
	}
	var ran []string
	inspector := &Inspector{
		HomeDir:    home,
		HTTPClient: &http.Client{Transport: offline{}},
		Getenv:     func(string) string { return "" },
		LookPath: func(name string) (string, error) {
			if name == "mise" {
				return "/opt/mise", nil
			}
			if _, ok := files[name]; ok || name == tool.Binary && path != "" {
				return map[bool]string{true: name, false: path}[ok], nil
			}
			return "", errors.New("not found")
		},
		ReadLink: func(name string) (string, error) {
			if name == path && link != "" {
				return link, nil
			}
			return "", errors.New("not a link")
		},
		Stat: func(name string) (os.FileInfo, error) {
			if _, ok := files[name]; ok {
				return os.Stat(regular)
			}
			return nil, os.ErrNotExist
		},
		Writable: func(name string) bool { return !h.readOnly || strings.HasPrefix(name, home) },
		ReadFile: func(name string) ([]byte, error) {
			if content, ok := files[name]; ok {
				return []byte(content), nil
			}
			return nil, os.ErrNotExist
		},
		Glob: func(pattern string) ([]string, error) {
			var found []string
			for name := range files {
				if ok, _ := filepath.Match(pattern, name); ok {
					found = append(found, name)
				}
			}
			return found, nil
		},
		Runner: &fakeRunner{respond: func(_ context.Context, name string, args ...string) ([]byte, error) {
			command := strings.Join(args, " ")
			switch {
			case name == "/opt/mise" && strings.HasPrefix(command, "ls") && strings.Contains(command, "--global"):
				return []byte(expand(h.global)), nil
			case name == "/opt/mise" && strings.HasPrefix(command, "ls"):
				return []byte(expand(h.installed)), nil
			case name == "/opt/mise" && strings.HasPrefix(command, "latest"):
				return []byte("2.0.0"), nil
			case name == "dpkg-query" && args[0] == "-S":
				return h.dpkgSearch(args[1:])
			case name == path && h.deadShim:
				return []byte("mise ERROR No version is set for shim: x\nmise ERROR Version: 2026.10.15"), errors.New("exit status 1")
			case name == path || strings.HasPrefix(name, home):
				ran = append(ran, name)
				return []byte(version), nil
			}
			return nil, errors.New("unexpected command: " + name + " " + command)
		}},
	}
	cat := testCatalog(tool)
	states := inspector.InspectUpstream(context.Background(), cat, inspector.InspectLocal(context.Background(), cat), nil)
	state := states[tool.ID]
	hide := func(s string) string { return strings.ReplaceAll(s, home, "HOME") }
	state.BinaryPath, state.ShadowedBy, state.RemovalCommand = hide(state.BinaryPath), hide(state.ShadowedBy), hide(state.RemovalCommand)
	for index := range ran {
		ran[index] = hide(ran[index])
	}
	return state, ran
}

// outcome sums up what a plan would do: "blocked", or the command, plus what
// happens to the old copy of an adopted tool.
func outcome(tool domain.Tool, state domain.ToolState, action domain.DesiredAction) string {
	plan := domain.BuildActionPlan([]domain.Tool{tool}, map[string]domain.ToolState{tool.ID: state},
		map[string]domain.DesiredAction{tool.ID: action}, true, "")
	step := plan.Steps()[0]
	switch {
	case step.Blocked != "":
		return "blocked"
	case step.StrayBinaryPath == "":
		return step.Command
	case step.StrayRemovable():
		return step.Command + "; may delete the old copy: " + step.StrayRemovalCommand()
	default:
		return step.Command + "; keeps the old copy"
	}
}

func TestOwnershipCases(t *testing.T) {
	t.Parallel()
	const (
		ompAdopt = "mise use --global github:can1357/oh-my-pi@latest"
		ompNPM   = "/node_modules/@oh-my-pi/pi-coding-agent/omp"
	)
	omp, synth := globalMiseTools()["omp"].tool, globalMiseTools()["synth"].tool
	node := runtimeTestTool()
	opencode := testTool("opencode", "opencode", domain.BackendVendor, "@opencode/cli")
	opencode.VendorPath = "~/.opencode/bin/opencode"
	opencode.InstallCmd, opencode.UpdateCmd, opencode.RemoveCmd = "install opencode", "update opencode", "remove opencode"
	dust := testTool("dust", "dust", domain.BackendMiseAqua, "bootandy/dust")
	codex := testTool("codex", "codex", domain.BackendMiseNPM, "@openai/codex")
	opencodeNPM := opencode
	opencodeNPM.Backend, opencodeNPM.InstallCmd, opencodeNPM.UpdateCmd = domain.BackendMiseNPM, "", ""
	gemini := testTool("gemini-cli", "gemini", domain.BackendMiseNPM, "@google/gemini-cli")
	gh := testTool("gh", "gh", domain.BackendAPT, "gh")
	boardwalk := testTool("boardwalk", "boardwalk", domain.BackendMiseGitHub, "juanrubio/boardwalk")

	for _, test := range []struct {
		name           string
		tool           domain.Tool
		host           host
		owner          domain.Owner
		outdated       bool
		update, remove string
		mustNotRun     bool
	}{
		// The six cases that earlier releases fixed one by one.
		{
			name: "0.6.4 Oh My Pi from npm", tool: omp,
			host:  host{path: "HOME/.local/bin/omp", link: "HOME/.local/lib" + ompNPM},
			owner: domain.OwnerNPM, update: "blocked", remove: "blocked", mustNotRun: true,
		},
		{
			name: "0.6.4 Oh My Pi from Bun", tool: omp,
			host:  host{path: "HOME/.bun/bin/omp", link: "HOME/.bun/install/global" + ompNPM},
			owner: domain.OwnerBun, update: "blocked", remove: "blocked", mustNotRun: true,
		},
		{
			name: "0.6.5 OpenCode where its installer puts it", tool: opencode,
			host:  host{path: "HOME/.opencode/bin/opencode"},
			owner: domain.OwnerVendor, update: "update opencode", remove: "remove opencode",
		},
		{
			name: "0.6.6 Node from nvm", tool: node,
			host:  host{path: "HOME/.nvm/versions/node/v1.0.0/bin/node"},
			owner: domain.OwnerNVM, update: "blocked", remove: "blocked",
		},
		{
			name: "0.6.6 Node from APT", tool: node,
			host:  host{path: "/usr/bin/node", dpkgFiles: []string{"/usr/bin/node"}},
			owner: domain.OwnerAPT, update: "blocked", remove: "blocked",
		},
		{
			name: "0.6.7 Synth City in a project's mise config", tool: synth,
			host: host{
				path: "HOME/.local/share/mise/shims/synth", link: "HOME/.local/bin/mise",
				installed: `{"github:albiexai/synth-city":[{"version":"1.0.0","installed":true}]}`,
			},
			owner: domain.OwnerMiseProject, update: "blocked", remove: "blocked", mustNotRun: true,
		},
		{
			name: "0.6.8 a leftover ubi entry and another binary", tool: boardwalk,
			host: host{
				path:  "HOME/.local/bin/boardwalk",
				files: map[string]string{"HOME/.config/mise/config.toml": "[tools]\n\"ubi:juanrubio/boardwalk\" = \"latest\"\n"},
			},
			owner: domain.OwnerStandalone, outdated: true,
			update: "mise use --global github:juanrubio/boardwalk@latest; may delete the old copy: rm HOME/.local/bin/boardwalk",
			remove: "rm HOME/.local/bin/boardwalk",
		},
		{
			name: "0.6.9 a standalone Oh My Pi", tool: omp,
			host:  host{path: "/usr/local/bin/omp"},
			owner: domain.OwnerStandalone, outdated: true,
			update: ompAdopt + "; may delete the old copy: sudo rm /usr/local/bin/omp",
			remove: "sudo rm /usr/local/bin/omp",
		},

		// Copies of ordinary tools that were deleted behind their owner's back.
		{
			name: "dust from APT", tool: dust,
			host:  host{path: "/usr/bin/dust", dpkgFiles: []string{"/usr/bin/dust"}},
			owner: domain.OwnerAPT, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "dust in a system directory that dpkg does not know", tool: dust,
			host:  host{path: "/usr/bin/dust"},
			owner: domain.OwnerUnknown, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "dust from Homebrew", tool: dust,
			host:  host{path: "/home/linuxbrew/.linuxbrew/bin/dust", link: "/home/linuxbrew/.linuxbrew/Cellar/dust/1.0.0/bin/dust"},
			owner: domain.OwnerHomebrew, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "Gemini CLI from a Homebrew formula that uses npm", tool: gemini,
			host: host{
				path:  "/home/linuxbrew/.linuxbrew/bin/gemini",
				link:  "/home/linuxbrew/.linuxbrew/Cellar/gemini-cli/1.0.0/libexec/lib/node_modules/@google/gemini-cli/dist/index.js",
				files: map[string]string{"/home/linuxbrew/.linuxbrew/bin/npm": ""},
			},
			owner: domain.OwnerHomebrew, outdated: true,
			update: "mise use --global npm:@google/gemini-cli@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "Codex from a deb that uses npm's directories", tool: codex,
			host: host{
				path:      "/usr/bin/codex",
				link:      "/usr/lib/node_modules/@openai/codex/bin/codex.js",
				files:     map[string]string{"/usr/bin/npm": ""},
				dpkgFiles: []string{"/usr/bin/codex"},
			},
			owner: domain.OwnerAPT, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "GitHub CLI from another APT package", tool: gh,
			host:  host{path: "/usr/bin/gh", dpkgFiles: []string{"/usr/bin/gh"}},
			owner: domain.OwnerUnknown,
			// apt replaces the file or refuses; upgrading a package that isn't
			// installed would do nothing.
			update: "sudo apt-get install -y gh", remove: "blocked",
		},
		{
			name: "OpenCode moved to npm in a user catalog", tool: opencodeNPM,
			host:  host{path: "HOME/.opencode/bin/opencode"},
			owner: domain.OwnerUnknown, outdated: true,
			update: "mise use --global npm:@opencode/cli@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "dust linked to a build directory", tool: dust,
			host:  host{path: "HOME/.local/bin/dust", link: "HOME/src/dust/target/release/dust"},
			owner: domain.OwnerUnknown, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "Codex from Bun", tool: codex,
			host:  host{path: "HOME/.bun/bin/codex", link: "HOME/.bun/install/global/node_modules/@openai/codex/bin/codex.js"},
			owner: domain.OwnerBun, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; keeps the old copy", remove: "blocked",
		},

		{
			name: "dust from pip", tool: dust,
			host: host{path: "HOME/.local/bin/dust", files: map[string]string{
				"HOME/.local/lib/python3.13/site-packages/dust-1.0.0.dist-info/RECORD": "../../../bin/dust,sha256=abc,100\n",
			}},
			owner: domain.OwnerPip, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "dust from pip under mise's Python", tool: dust,
			host: host{path: "HOME/.local/share/mise/installs/python/3.13/bin/dust", files: map[string]string{
				"HOME/.local/share/mise/installs/python/3.13/lib/python3.13/site-packages/dust-1.0.0.dist-info/RECORD": "../../../bin/dust,sha256=abc,100\n",
			}},
			owner: domain.OwnerPip, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "dust from another mise entry", tool: dust,
			host: host{
				path: "HOME/.local/share/mise/shims/dust", link: "HOME/.local/bin/mise",
				installed: `{"cargo:du-dust":[{"version":"1.0.0","installed":true}]}`,
			},
			owner: domain.OwnerUnknown, outdated: true,
			update: "mise use --global aqua:bootandy/dust@latest", remove: "blocked",
		},

		// npm has an uninstall command, so its copies can go through it.
		{
			name: "Codex from the system's npm", tool: codex,
			host: host{
				path:  "/usr/bin/codex",
				link:  "/usr/lib/node_modules/@openai/codex/bin/codex.js",
				files: map[string]string{"/usr/bin/npm": ""}, readOnly: true,
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; keeps the old copy", remove: "blocked",
		},
		{
			name: "boardwalk from npm under mise's Node, with a leftover ubi entry", tool: boardwalk,
			host: host{
				path: "HOME/.local/share/mise/installs/node/24/bin/boardwalk",
				link: "HOME/.local/share/mise/installs/node/24/lib/node_modules/boardwalk/bin/boardwalk",
				files: map[string]string{
					"HOME/.local/share/mise/installs/node/24/bin/npm": "",
					"HOME/.config/mise/config.toml":                   "[tools]\n\"ubi:juanrubio/boardwalk\" = \"latest\"\n",
				},
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global github:juanrubio/boardwalk@latest; may delete the old copy: HOME/.local/share/mise/installs/node/24/bin/npm uninstall -g --prefix HOME/.local/share/mise/installs/node/24 boardwalk",
			remove: "HOME/.local/share/mise/installs/node/24/bin/npm uninstall -g --prefix HOME/.local/share/mise/installs/node/24 boardwalk",
		},
		{
			name: "Codex from an npm in /usr/local that belongs to the user", tool: codex,
			host: host{
				path:  "/usr/local/bin/codex",
				link:  "/usr/local/lib/node_modules/@openai/codex/bin/codex.js",
				files: map[string]string{"/usr/local/bin/npm": ""},
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; may delete the old copy: /usr/local/bin/npm uninstall -g --prefix /usr/local @openai/codex",
			remove: "/usr/local/bin/npm uninstall -g --prefix /usr/local @openai/codex",
		},
		{
			name: "Codex from Homebrew's npm", tool: codex,
			host: host{
				path:  "/home/linuxbrew/.linuxbrew/bin/codex",
				link:  "/home/linuxbrew/.linuxbrew/lib/node_modules/@openai/codex/bin/codex.js",
				files: map[string]string{"/home/linuxbrew/.linuxbrew/bin/npm": ""},
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; may delete the old copy: /home/linuxbrew/.linuxbrew/bin/npm uninstall -g --prefix /home/linuxbrew/.linuxbrew @openai/codex",
			remove: "/home/linuxbrew/.linuxbrew/bin/npm uninstall -g --prefix /home/linuxbrew/.linuxbrew @openai/codex",
		},
		{
			name: "Codex from npm under mise's Node", tool: codex,
			host: host{
				path:  "HOME/.local/share/mise/installs/node/24/bin/codex",
				link:  "HOME/.local/share/mise/installs/node/24/lib/node_modules/@openai/codex/bin/codex.js",
				files: map[string]string{"HOME/.local/share/mise/installs/node/24/bin/npm": ""},
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; may delete the old copy: HOME/.local/share/mise/installs/node/24/bin/npm uninstall -g --prefix HOME/.local/share/mise/installs/node/24 @openai/codex",
			remove: "HOME/.local/share/mise/installs/node/24/bin/npm uninstall -g --prefix HOME/.local/share/mise/installs/node/24 @openai/codex",
		},
		{
			name: "Codex from npm", tool: codex,
			host: host{
				path:  "HOME/.nvm/versions/node/v24/bin/codex",
				link:  "HOME/.nvm/versions/node/v24/lib/node_modules/@openai/codex/bin/codex.js",
				files: map[string]string{"HOME/.nvm/versions/node/v24/bin/npm": ""},
			},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; may delete the old copy: HOME/.nvm/versions/node/v24/bin/npm uninstall -g --prefix HOME/.nvm/versions/node/v24 @openai/codex",
			remove: "HOME/.nvm/versions/node/v24/bin/npm uninstall -g --prefix HOME/.nvm/versions/node/v24 @openai/codex",
		},
		{
			name: "Codex from an npm that is gone", tool: codex,
			host:  host{path: "HOME/.local/bin/codex", link: "HOME/.local/lib/node_modules/@openai/codex/bin/codex.js"},
			owner: domain.OwnerNPM, outdated: true,
			update: "mise use --global npm:@openai/codex@latest; keeps the old copy", remove: "blocked",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			state, ran := test.host.inspect(t, test.tool)
			if state.Owner != test.owner {
				t.Errorf("owner = %q, want %q (%s)", state.Owner, test.owner, state.ProvenanceDetail)
			}
			if state.LegacySpec != "" {
				t.Errorf("a config entry claimed this copy: %q", state.LegacySpec)
			}
			if test.mustNotRun && len(ran) > 0 {
				t.Errorf("ran %v", ran)
			}
			if state.IsOutdated() != test.outdated {
				t.Errorf("outdated = %v (%q, latest %q), want %v", state.IsOutdated(), state.InstalledVersion, state.LatestVersion, test.outdated)
			}
			if got := outcome(test.tool, state, domain.ActionUpdate); got != test.update {
				t.Errorf("update: %s\n   want: %s", got, test.update)
			}
			if got := outcome(test.tool, state, domain.ActionRemove); got != test.remove {
				t.Errorf("remove: %s\n   want: %s", got, test.remove)
			}
		})
	}
}

// TestMiseInstallsThatNothingHereUses covers versions that mise keeps on disk
// although no config that applies here asks for them. They can't be started here,
// and "mise upgrade" ignores them.
func TestMiseInstallsThatNothingHereUses(t *testing.T) {
	t.Parallel()
	const (
		shim   = "HOME/.local/share/mise/shims/tool"
		mise   = "HOME/.local/bin/mise"
		github = `"github:owner/tool":[{"version":"1.0.0","install_path":"HOME/installs/github-owner-tool/1.0.0","installed":true,"active":%s}]`
		ubi    = `"ubi:owner/tool":[{"version":"0.5.0","install_path":"HOME/installs/ubi-owner-tool/0.5.0","installed":true,"active":false}]`
	)
	active, inactive := strings.ReplaceAll(github, "%s", "true"), strings.ReplaceAll(github, "%s", "false")
	tool := testTool("tool", "tool", domain.BackendMiseGitHub, "owner/tool")

	for _, test := range []struct {
		name string
		host host
		want string // the installed version
	}{
		// mise lists these alike: files that a removal left behind, a version
		// that only another project uses, and one that is still running.
		{"no config here asks for it", host{path: shim, link: mise, deadShim: true, installed: "{" + inactive + "}", global: "{}"}, ""},
		{"the same without a shim", host{installed: "{" + inactive + "}", global: "{}"}, ""},
		{"an old ubi copy left", host{path: shim, link: mise, deadShim: true, installed: "{" + ubi + "}", global: "{}"}, ""},
		{"installed, with an old ubi copy left", host{path: shim, link: mise, installed: "{" + active + "," + ubi + "}", global: "{" + active + "}"}, "1.0.0"},
		{"only the project here uses it", host{path: shim, link: mise, installed: "{" + active + "}", global: "{}"}, "1.0.0"},
		{"the project here asks for a version that is missing", host{path: shim, link: mise, deadShim: true, installed: "{" + inactive + "}", global: "{" + active + "}"}, "1.0.0"},
		{"the same, with an older version left", host{
			path: shim, link: mise, deadShim: true, global: "{" + active + "}",
			installed: strings.Replace("{"+inactive+"}", "[", `[{"version":"0.9.0","install_path":"HOME/installs/github-owner-tool/0.9.0","installed":true,"active":false},`, 1),
		}, "1.0.0"},
		{"a global config that mise can't read", host{path: shim, link: mise, installed: "{" + inactive + "}", global: "mise ERROR"}, "1.0.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			state, _ := test.host.inspect(t, tool)
			if state.InstalledVersion != test.want || state.IsInstalled() != (test.want != "") {
				t.Errorf("installed = %v, version %q, want %q (%s)", state.IsInstalled(), state.InstalledVersion, test.want, state.ProvenanceDetail)
			}
			if state.IsOutdated() != (test.want != "") {
				t.Errorf("outdated = %v", state.IsOutdated())
			}
			// Removing a leftover must be possible: it deletes the files.
			remove := "mise unuse --global github:owner/tool && mise prune --tools --yes github:owner/tool"
			if got := outcome(tool, state, domain.ActionRemove); got != remove {
				t.Errorf("remove: %s\n   want: %s", got, remove)
			}
		})
	}
}

// TestShadowOwnersOfOrdinaryTools covers the offer to delete a copy that hides
// the managed one, for tools without special catalog fields.
func TestShadowOwnersOfOrdinaryTools(t *testing.T) {
	t.Parallel()
	dust := testTool("dust", "dust", domain.BackendMiseAqua, "bootandy/dust")
	const inventory = `{"aqua:bootandy/dust":[{"version":"2.0.0","install_path":"HOME/.local/share/mise/installs/aqua-bootandy-dust/2.0.0","installed":true}]}`
	for _, test := range []struct {
		name  string
		host  host
		owner domain.Owner
		want  string
	}{
		{"standalone", host{path: "/usr/local/bin/dust"}, domain.OwnerStandalone, "sudo rm /usr/local/bin/dust"},
		{"go install", host{path: "HOME/go/bin/dust"}, domain.OwnerStandalone, "rm HOME/go/bin/dust"},
		{"APT", host{path: "/usr/bin/dust", dpkgFiles: []string{"/usr/bin/dust"}}, domain.OwnerAPT, ""},
		{"APT with a merged /usr", host{path: "/usr/bin/dust", dpkgFiles: []string{"/bin/dust"}}, domain.OwnerAPT, ""},
		{"APT through /bin", host{path: "/bin/dust", dpkgFiles: []string{"/usr/bin/dust"}}, domain.OwnerAPT, ""},
		{"unknown", host{path: "/opt/tools/dust"}, domain.OwnerUnknown, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			test.host.installed = inventory
			state, _ := test.host.inspect(t, dust)
			if state.ShadowedBy != test.host.path || state.ShadowVersion != "1.0.0" || state.ShadowOwner != test.owner {
				t.Errorf("shadow = %q (%s) owned by %q, want %q owned by %q",
					state.ShadowedBy, state.ShadowVersion, state.ShadowOwner, test.host.path, test.owner)
			}
			if got := state.ShadowRemovalCommand(dust); got != test.want {
				t.Errorf("removal = %q, want %q", got, test.want)
			}
		})
	}
}

// TestLinkToAProjectShimIsNotRun covers a runtime found through a link to a
// mise shim: running it can install whatever the current project asks for.
func TestLinkToAProjectShimIsNotRun(t *testing.T) {
	t.Parallel()
	state, ran := host{path: "HOME/.local/bin/node", link: "HOME/.local/bin/mise"}.inspect(t, runtimeTestTool())
	if state.IsInstalled() || len(ran) > 0 {
		t.Fatalf("state = %+v, ran %v; want not installed and nothing run", state, ran)
	}
}

// dpkgSearch answers dpkg-query -S, which prints every match but fails when it
// doesn't know one of the names.
func (h host) dpkgSearch(names []string) ([]byte, error) {
	var out strings.Builder
	var err error
	for _, name := range names {
		if slices.Contains(h.dpkgFiles, name) {
			out.WriteString("some-package: " + name + "\n")
			continue
		}
		out.WriteString("dpkg-query: no path found matching pattern " + name + "\n")
		err = errors.New("exit status 1")
	}
	return []byte(out.String()), err
}

// TestOwnerOfAMissingCopyIsEmpty covers a copy that the user deleted by hand
// after the last scan: nobody owns it, so it doesn't count as taken over.
func TestOwnerOfAMissingCopyIsEmpty(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	path := filepath.Join(home, ".local", "bin", "dust")
	dust := testTool("dust", "dust", domain.BackendMiseAqua, "bootandy/dust")
	inspector := NewInspector(home)
	if got := inspector.OwnerOf(dust, path); got != "" {
		t.Fatalf("owner of a missing file = %q, want none", got)
	}
	writeTestFile(t, path, "binary", 0o755)
	if got := inspector.OwnerOf(dust, path); got != domain.OwnerStandalone {
		t.Fatalf("owner = %q, want standalone", got)
	}
}

// TestSystemNPMCopyShowsHowToRemoveIt covers a copy that Outfitter leaves alone
// because only root can change it: the refusal says what the user can run.
func TestSystemNPMCopyShowsHowToRemoveIt(t *testing.T) {
	t.Parallel()
	codex := testTool("codex", "codex", domain.BackendMiseNPM, "@openai/codex")
	state, _ := host{
		path:  "/usr/bin/codex",
		link:  "/usr/lib/node_modules/@openai/codex/bin/codex.js",
		files: map[string]string{"/usr/bin/npm": ""}, readOnly: true,
	}.inspect(t, codex)
	plan := domain.BuildActionPlan([]domain.Tool{codex}, map[string]domain.ToolState{"codex": state},
		map[string]domain.DesiredAction{"codex": domain.ActionRemove}, true, "")
	const want = "to remove it: sudo /usr/bin/npm uninstall -g --prefix /usr @openai/codex"
	if len(plan.Removals) != 1 || !strings.Contains(plan.Removals[0].Blocked, want) {
		t.Fatalf("removals = %+v, want one blocked with %q", plan.Removals, want)
	}
}
