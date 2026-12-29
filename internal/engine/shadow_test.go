package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

// globalMiseTools are the catalog tools Outfitter manages only through the
// global mise config, with the inventory key each one is listed under.
func globalMiseTools() map[string]struct {
	tool domain.Tool
	key  string
} {
	uv := testTool("uv", "uv", domain.BackendMiseGitHub, "uv")
	uv.Runtime = true
	type entry = struct {
		tool domain.Tool
		key  string
	}
	return map[string]entry{
		"node":  {runtimeTestTool(), "node"},
		"uv":    {uv, "uv"},
		"omp":   {testTool("omp", "omp", domain.BackendMiseGitHub, "can1357/oh-my-pi"), "github:can1357/oh-my-pi"},
		"synth": {testTool("synth-city", "synth", domain.BackendMiseGitHub, "albiexai/synth-city"), "github:albiexai/synth-city"},
	}
}

// inspectShadowed inspects one globally managed tool (2.0.0 in mise) while
// binary comes first on PATH and reports version.
func inspectShadowed(t *testing.T, name, home, binary, target, version string) domain.ToolState {
	t.Helper()
	tool := globalMiseTools()[name].tool
	inspector := shadowInspector(t, name, home, binary, target, version, nil)
	return inspector.InspectLocal(context.Background(), testCatalog(tool))[tool.ID]
}

// shadowInspector fakes a host with one shadowing copy. target is where the
// binary links to; it is empty for a regular file. files are further files,
// by path, that exist on it. No path is read from the real host.
func shadowInspector(t *testing.T, name, home, binary, target, version string, files map[string]string) *Inspector {
	t.Helper()
	entry := globalMiseTools()[name]
	regular := filepath.Join(home, "regular")
	writeTestFile(t, regular, "binary", 0o755)
	return &Inspector{
		HomeDir:  home,
		Getenv:   func(string) string { return "" },
		LookPath: lookPathFromMap(map[string]string{entry.tool.Binary: binary, "mise": "/opt/mise"}),
		ReadLink: func(path string) (string, error) {
			if path == binary && target != "" {
				return target, nil
			}
			return "", errors.New("not a link")
		},
		Stat: func(path string) (os.FileInfo, error) {
			if _, ok := files[path]; ok || path == binary || path == target {
				return os.Stat(regular)
			}
			return nil, os.ErrNotExist
		},
		ReadFile: func(path string) ([]byte, error) {
			if content, ok := files[path]; ok {
				return []byte(content), nil
			}
			return nil, os.ErrNotExist
		},
		Glob: func(pattern string) ([]string, error) {
			var found []string
			for path := range files {
				if ok, err := filepath.Match(pattern, path); err != nil {
					return nil, err
				} else if ok {
					found = append(found, path)
				}
			}
			return found, nil
		},
		Runner: &fakeRunner{respond: func(_ context.Context, program string, args ...string) ([]byte, error) {
			if program == "/opt/mise" && strings.Contains(strings.Join(args, " "), "--global") {
				return []byte(`{"` + entry.key + `":[{"version":"2.0.0","requested_version":"latest","install_path":"` +
					filepath.Join(home, miseInstallDir(entry.key), "2.0.0") + `","installed":true,"active":true}]}`), nil
			}
			if program == binary {
				return []byte(version), nil
			}
			return nil, errors.New("unexpected command " + program)
		}},
	}
}

// miseInstallDir is where mise keeps the versions of an inventory key.
func miseInstallDir(key string) string {
	return ".local/share/mise/installs/" + strings.NewReplacer(":", "-", "/", "-").Replace(key)
}

func TestGlobalMiseToolsWarnAboutShadowingCopies(t *testing.T) {
	t.Parallel()
	const home = "HOME"
	for _, test := range []struct {
		name, tool, binary, target string
		wantOwner                  string
		wantRemoval                string
	}{
		{"node standalone", "node", home + "/.local/bin/node", "", "", "rm " + home + "/.local/bin/node"},
		{"uv standalone", "uv", home + "/.local/bin/uv", "", "", "rm " + home + "/.local/bin/uv"},
		{"omp standalone", "omp", home + "/.local/bin/omp", "", "", "rm " + home + "/.local/bin/omp"},
		{"synth standalone", "synth", "/usr/local/bin/synth", "", "", "sudo rm /usr/local/bin/synth"},

		{"node from nvm", "node", home + "/.nvm/versions/node/v20.1.0/bin/node", "", "nvm", ""},
		{"node from apt", "node", "/usr/bin/node", "", "APT", ""},
		{"uv from apt", "uv", "/usr/bin/uv", "", "APT", ""},
		{"uv from an unknown manager", "uv", home + "/.cargo/bin/uv", "", "another manager", ""},
		{"omp from npm", "omp", home + "/.local/bin/omp", home + "/.local/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", "npm", ""},
		{"omp from npm under nvm", "omp", home + "/.nvm/versions/node/v20/bin/omp", home + "/.nvm/versions/node/v20/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", "npm", ""},
		{"omp from Bun", "omp", home + "/.bun/bin/omp", home + "/.bun/install/global/node_modules/@oh-my-pi/pi-coding-agent/omp", "Bun", ""},
		{"omp from npm under mise's Node", "omp", home + "/.local/share/mise/installs/node/lts/bin/omp", home + "/.local/share/mise/installs/node/lts/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", "npm", ""},
		{"uv from pip under mise's Python", "uv", home + "/.local/share/mise/installs/python/3.13/bin/uv", "", "another manager", ""},
		{"synth linked elsewhere", "synth", home + "/.local/bin/synth", home + "/src/synth-city/synth", "another manager", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			expand := func(s string) string { return strings.ReplaceAll(s, home, dir) }

			state := inspectShadowed(t, test.tool, dir, expand(test.binary), expand(test.target), "1.0.0")

			if state.InstalledVersion != "2.0.0" || state.Provenance != domain.ProvenanceMise {
				t.Fatalf("state = %+v, want 2.0.0 owned by mise", state)
			}
			if state.ShadowedBy != expand(test.binary) || state.ShadowVersion != "1.0.0" {
				t.Errorf("shadow = %q (%q), want %q (1.0.0)", state.ShadowedBy, state.ShadowVersion, expand(test.binary))
			}
			if state.ShadowOwner != test.wantOwner {
				t.Errorf("ShadowOwner = %q, want %q", state.ShadowOwner, test.wantOwner)
			}
			if got := state.ShadowRemovalCommand(); got != expand(test.wantRemoval) {
				t.Errorf("ShadowRemovalCommand() = %q, want %q", got, expand(test.wantRemoval))
			}
		})
	}
}

func TestGlobalMiseToolsDoNotWarnAboutTheirOwnCopy(t *testing.T) {
	t.Parallel()
	for name, entry := range globalMiseTools() {
		for _, own := range []struct{ name, binary, target string }{
			{"shim", ".local/share/mise/shims/" + entry.tool.Binary, ".local/bin/mise"},
			{"install", miseInstallDir(entry.key) + "/latest/bin/" + entry.tool.Binary, ""},
			// Links are followed to the mise binary itself, past the shim.
			{"link to the shim", ".local/bin/" + entry.tool.Binary, ".local/bin/mise"},
		} {
			t.Run(name+" "+own.name, func(t *testing.T) {
				t.Parallel()
				home := t.TempDir()
				binary, target := filepath.Join(home, own.binary), ""
				if own.target != "" {
					target = filepath.Join(home, own.target)
				}
				inspector := shadowInspector(t, name, home, binary, target, "1.0.0", nil)
				state := inspector.InspectLocal(context.Background(), testCatalog(entry.tool))[entry.tool.ID]
				if state.ShadowedBy != "" || state.ShadowOwner != "" {
					t.Fatalf("mise's own copy reported as a shadow: %+v", state)
				}
				if runner, ok := inspector.Runner.(*fakeRunner); !ok || runner.called(binary, "--version") {
					t.Fatal("mise's own copy was executed, which can install a version")
				}
			})
		}
	}
}

// TestRegularFilesOfOtherManagersAreOwned covers managers that leave a plain
// file, not a link, in a user bin directory.
func TestRegularFilesOfOtherManagersAreOwned(t *testing.T) {
	t.Parallel()
	const record = "../../../bin/uv,sha256=abc,100\nuv/__init__.py,sha256=def,10\n"
	for _, test := range []struct {
		name, tool, binary string
		files              map[string]string
		wantOwner          string
	}{
		{"uv from pip --user", "uv", "HOME/.local/bin/uv", map[string]string{
			"HOME/.local/lib/python3.13/site-packages/uv-0.9.28.dist-info/RECORD": record,
		}, "pip"},
		{"uv from system pip", "uv", "/usr/local/bin/uv", map[string]string{
			"/usr/local/lib/python3.13/dist-packages/uv-0.9.28.dist-info/RECORD": record,
		}, "pip"},
		{"uv next to an unrelated Python package", "uv", "HOME/.local/bin/uv", map[string]string{
			"HOME/.local/lib/python3.13/site-packages/uvicorn-0.40.0.dist-info/RECORD": "../../../bin/uvicorn,sha256=abc,100\n",
		}, ""},
		{"node from n", "node", "/usr/local/bin/node", map[string]string{
			"/usr/local/n/versions/node": "",
		}, "n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			files := make(map[string]string, len(test.files))
			for path, content := range test.files {
				files[strings.Replace(path, "HOME", home, 1)] = content
			}
			binary := strings.Replace(test.binary, "HOME", home, 1)
			tool := globalMiseTools()[test.tool].tool
			state := shadowInspector(t, test.tool, home, binary, "", "1.0.0", files).
				InspectLocal(context.Background(), testCatalog(tool))[tool.ID]
			if state.ShadowedBy != binary || state.ShadowOwner != test.wantOwner {
				t.Fatalf("shadow = %q owned by %q, want %q owned by %q",
					state.ShadowedBy, state.ShadowOwner, binary, test.wantOwner)
			}
		})
	}
}
