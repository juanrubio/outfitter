package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/domain"
)

func TestInspectLocalDetectsLegacyUbiInstall(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeTestFile(t, filepath.Join(home, ".config", "mise", "config.toml"),
		"[tools]\n\"ubi:juanrubio/boardwalk\" = { version = \"latest\", exe = \"boardwalk\" }\n", 0o644)
	oldBinary := filepath.Join(home, ".local", "share", "mise", "installs", "ubi-juanrubio-boardwalk", "latest", "boardwalk")
	writeTestFile(t, oldBinary, "binary", 0o755)

	// mise >= 2026.12 omits ubi tools from its inventory.
	runner := &fakeRunner{respond: func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == oldBinary {
			return []byte("boardwalk version v0.6.0\n"), nil
		}
		if filepath.Base(name) == "mise" {
			return []byte("{}"), nil
		}
		return nil, errors.New("unexpected command")
	}}
	inspector := (&Inspector{
		HomeDir:  home,
		Runner:   runner,
		Getenv:   func(string) string { return "" },
		LookPath: lookPathFromMap(map[string]string{"mise": "/usr/bin/mise"}),
	})
	cat := testCatalog(testTool("boardwalk", "boardwalk", domain.BackendMiseGitHub, "juanrubio/boardwalk"))

	state := inspector.InspectLocal(context.Background(), cat)["boardwalk"]

	if state.LegacySpec != "ubi:juanrubio/boardwalk" || state.LegacyRequest != "latest" {
		t.Fatalf("legacy = %q@%q", state.LegacySpec, state.LegacyRequest)
	}
	if state.InstalledVersion != "0.6.0" || state.Provenance != domain.ProvenanceMise {
		t.Fatalf("version=%q provenance=%q", state.InstalledVersion, state.Provenance)
	}
	state.LatestVersion = "0.6.0"
	if !state.IsOutdated() {
		t.Fatal("legacy install must be offered as an update")
	}
}

func TestLegacyUbiProvenance(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, pkg, repo, onPath, output string
		wantLegacy                      bool
		wantVersion                     string
	}{
		{
			name: "dead shim output is not a version",
			pkg:  "owner/tool", repo: "owner/tool", onPath: ".local/share/mise/shims/tool",
			output:     "mise ERROR tool is not a valid shim\nmise ERROR Version: 2026.12.9",
			wantLegacy: true, wantVersion: "1.2.3",
		},
		{
			name: "external binary keeps its own provenance",
			pkg:  "owner/tool", repo: "owner/tool", onPath: "other/tool",
			output: "tool 9.9.9", wantVersion: "9.9.9",
		},
		{
			name: "registry short name matches its old repo",
			pkg:  "broot", repo: "Canop/broot",
			wantLegacy: true, wantVersion: "1.2.3",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			writeTestFile(t, filepath.Join(home, ".config", "mise", "config.toml"),
				"[tools]\n\"ubi:"+tc.repo+"\" = \"latest\"\n", 0o644)
			slug := strings.ToLower(strings.ReplaceAll(tc.repo, "/", "-"))
			oldBinary := filepath.Join(home, ".local", "share", "mise", "installs", "ubi-"+slug, "latest", "tool")
			paths := map[string]string{"mise": "/usr/bin/mise"}
			if tc.onPath != "" {
				paths["tool"] = filepath.Join(home, tc.onPath)
			}
			runner := &fakeRunner{respond: func(_ context.Context, name string, _ ...string) ([]byte, error) {
				switch name {
				case oldBinary:
					return []byte("tool 1.2.3"), nil
				case paths["tool"]:
					return []byte(tc.output), nil
				default:
					return []byte("{}"), nil
				}
			}}
			inspector := &Inspector{
				HomeDir: home, Runner: runner, LookPath: lookPathFromMap(paths),
				Getenv: func(string) string { return "" },
			}
			cat := testCatalog(testTool("tool", "tool", domain.BackendMiseGitHub, tc.pkg))

			state := inspector.InspectLocal(context.Background(), cat)["tool"]

			if (state.LegacySpec != "") != tc.wantLegacy || state.InstalledVersion != tc.wantVersion {
				t.Fatalf("legacy=%q version=%q", state.LegacySpec, state.InstalledVersion)
			}
		})
	}
}
