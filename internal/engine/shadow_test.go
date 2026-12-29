package engine

import (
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
	omp := testTool("omp", "omp", domain.BackendMiseGitHub, "can1357/oh-my-pi")
	omp.GlobalOnly = true
	synth := testTool("synth-city", "synth", domain.BackendMiseGitHub, "albiexai/synth-city")
	synth.GlobalOnly = true
	type entry = struct {
		tool domain.Tool
		key  string
	}
	return map[string]entry{
		"node":  {runtimeTestTool(), "node"},
		"uv":    {uv, "uv"},
		"omp":   {omp, "github:can1357/oh-my-pi"},
		"synth": {synth, "github:albiexai/synth-city"},
	}
}

// globalInventory is what mise ls --global prints for an inventory key, at 2.0.0.
func globalInventory(key string) string {
	return `{"` + key + `":[{"version":"2.0.0","requested_version":"latest","install_path":"HOME/` +
		miseInstallDir(key) + `/2.0.0","installed":true,"active":true}]}`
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
		wantOwner                  domain.Owner
		wantRemoval                string
	}{
		{"node standalone", "node", home + "/.local/bin/node", "", domain.OwnerStandalone, "rm " + home + "/.local/bin/node"},
		{"uv standalone", "uv", home + "/.local/bin/uv", "", domain.OwnerStandalone, "rm " + home + "/.local/bin/uv"},
		{"omp standalone", "omp", home + "/.local/bin/omp", "", domain.OwnerStandalone, "rm " + home + "/.local/bin/omp"},
		{"synth standalone", "synth", "/usr/local/bin/synth", "", domain.OwnerStandalone, "sudo rm /usr/local/bin/synth"},

		{"node from nvm", "node", home + "/.nvm/versions/node/v20.1.0/bin/node", "", domain.OwnerNVM, ""},
		{"node from apt", "node", "/usr/bin/node", "", domain.OwnerAPT, ""},
		{"uv from apt", "uv", "/usr/bin/uv", "", domain.OwnerAPT, ""},
		{"uv from an unknown manager", "uv", home + "/.cargo/bin/uv", "", domain.OwnerUnknown, ""},
		{"omp from npm", "omp", home + "/.local/bin/omp", home + "/.local/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", domain.OwnerNPM, ""},
		{"omp from npm under nvm", "omp", home + "/.nvm/versions/node/v20/bin/omp", home + "/.nvm/versions/node/v20/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", domain.OwnerNPM, ""},
		{"omp from Bun", "omp", home + "/.bun/bin/omp", home + "/.bun/install/global/node_modules/@oh-my-pi/pi-coding-agent/omp", domain.OwnerBun, ""},
		{"omp from npm under mise's Node", "omp", home + "/.local/share/mise/installs/node/lts/bin/omp", home + "/.local/share/mise/installs/node/lts/lib/node_modules/@oh-my-pi/pi-coding-agent/omp", domain.OwnerNPM, ""},
		{"uv from pip under mise's Python", "uv", home + "/.local/share/mise/installs/python/3.13/bin/uv", "", domain.OwnerUnknown, ""},
		{"synth linked elsewhere", "synth", home + "/.local/bin/synth", home + "/src/synth-city/synth", domain.OwnerUnknown, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entry := globalMiseTools()[test.tool]
			h := host{path: test.binary, link: test.target, global: globalInventory(entry.key)}
			if strings.HasPrefix(test.binary, "/usr/bin/") {
				h.dpkgFiles = []string{test.binary}
			}
			state, _ := h.inspect(t, entry.tool)

			if state.InstalledVersion != "2.0.0" || state.Provenance != domain.ProvenanceMise {
				t.Fatalf("state = %+v, want 2.0.0 owned by mise", state)
			}
			if state.ShadowedBy != test.binary || state.ShadowVersion != "1.0.0" {
				t.Errorf("shadow = %q (%q), want %q (1.0.0)", state.ShadowedBy, state.ShadowVersion, test.binary)
			}
			if state.ShadowOwner != test.wantOwner {
				t.Errorf("ShadowOwner = %q, want %q", state.ShadowOwner, test.wantOwner)
			}
			if got := state.ShadowRemovalCommand(entry.tool); got != test.wantRemoval {
				t.Errorf("ShadowRemovalCommand() = %q, want %q", got, test.wantRemoval)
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
				h := host{path: "HOME/" + own.binary, global: globalInventory(entry.key)}
				if own.target != "" {
					h.link = "HOME/" + own.target
				}
				state, ran := h.inspect(t, entry.tool)
				if state.ShadowedBy != "" || state.ShadowOwner != "" {
					t.Fatalf("mise's own copy reported as a shadow: %+v", state)
				}
				if len(ran) > 0 {
					t.Fatalf("mise's own copy was executed, which can install a version: %v", ran)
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
		wantOwner          domain.Owner
	}{
		{"uv from pip --user", "uv", "HOME/.local/bin/uv", map[string]string{
			"HOME/.local/lib/python3.13/site-packages/uv-0.9.28.dist-info/RECORD": record,
		}, domain.OwnerPip},
		{"uv from system pip", "uv", "/usr/local/bin/uv", map[string]string{
			"/usr/local/lib/python3.13/dist-packages/uv-0.9.28.dist-info/RECORD": record,
		}, domain.OwnerPip},
		{"uv next to an unrelated Python package", "uv", "HOME/.local/bin/uv", map[string]string{
			"HOME/.local/lib/python3.13/site-packages/uvicorn-0.40.0.dist-info/RECORD": "../../../bin/uvicorn,sha256=abc,100\n",
		}, domain.OwnerStandalone},
		{"node from n", "node", "/usr/local/bin/node", map[string]string{
			"/usr/local/n/versions/node": "",
		}, domain.OwnerN},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entry := globalMiseTools()[test.tool]
			state, _ := host{path: test.binary, files: test.files, global: globalInventory(entry.key)}.inspect(t, entry.tool)
			if state.ShadowedBy != test.binary || state.ShadowOwner != test.wantOwner {
				t.Fatalf("shadow = %q owned by %q, want %q owned by %q",
					state.ShadowedBy, state.ShadowOwner, test.binary, test.wantOwner)
			}
		})
	}
}
