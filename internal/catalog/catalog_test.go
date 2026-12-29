package catalog_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/juanrubio/outfitter/internal/catalog"
	"github.com/juanrubio/outfitter/internal/domain"
)

func TestLoadDefault(t *testing.T) {
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}

	if cat.Settings != domain.DefaultSettings() {
		t.Fatalf("settings = %#v, want %#v", cat.Settings, domain.DefaultSettings())
	}

	// The only complete list of built-in tool IDs in the tests: adding or
	// removing a tool is meant to change it, and nothing else here.
	categories := []struct {
		id    string
		num   int
		title string
		tools []string
	}{
		{"harnesses", 1, "CODING HARNESSES", []string{
			"claude-code", "codex", "muse", "antigravity-cli", "opencode", "pi", "omp", "copilot-cli",
		}},
		{"ai-tuis", 2, "AI TUIS & PERSONAL TOOLS", []string{
			"boardwalk", "trailmark", "quotary", "codexbar", "openusage", "synth-city",
		}},
		{"terminal", 3, "TERMINAL & SESSION MANAGEMENT", []string{
			"tmux", "byobu", "hive", "herdr", "gh", "gh-dash", "lazygit", "fzf", "delta", "glow", "ripgrep", "fd", "jq", "btop",
			"zoxide", "eza", "bat", "dust", "broot", "tig", "htop", "porthole",
		}},
		{"utilities", 4, "AGENT & CLI UTILITIES", []string{
			"browser-use", "openclaw", "mcporter", "oracle", "summarize", "wacli", "twitter-cli", "hcloud", "aws-cli", "cloudflare-cf", "wrangler", "tailscale", "visidata",
		}},
		{"runtimes", 5, "RUNTIMES", []string{"node", "uv"}},
	}
	if len(cat.Categories) != len(categories) {
		t.Fatalf("categories = %d, want %d", len(cat.Categories), len(categories))
	}
	var wantIDs []string
	for index, want := range categories {
		got := cat.Categories[index]
		if got.ID != want.id || got.Num != want.num || got.Title != want.title {
			t.Errorf("category %d = %#v, want %#v", index, got, want)
		}
		if ids := toolIDs(cat.ToolsByCategory(want.id)); !slices.Equal(ids, want.tools) {
			t.Errorf("%s tools = %v, want %v", want.id, ids, want.tools)
		}
		wantIDs = append(wantIDs, want.tools...)
	}
	if ids := toolIDs(cat.Tools); !slices.Equal(ids, wantIDs) {
		t.Errorf("tools = %v, want %v", ids, wantIDs)
	}

	assertProfilesMatchSource(t, cat)

	for _, tool := range cat.Tools {
		if tool.ID == "" || tool.Name == "" || tool.Binary == "" || tool.CategoryID == "" {
			t.Errorf("tool has empty required field: %#v", tool)
		}
		if !tool.Backend.IsValid() {
			t.Errorf("tool %q has invalid backend %q", tool.ID, tool.Backend)
		}
		if tool.Package == "" {
			t.Errorf("tool %q has no package", tool.ID)
		}
		if tool.InstallCmd == "" || tool.UpdateCmd == "" || tool.RemoveCmd == "" {
			t.Errorf("tool %q has an empty command", tool.ID)
		}
		if tool.RemoveCmd != tool.RemoveCommand() {
			t.Errorf("tool %q: remove_cmd is %q, but Outfitter runs %q", tool.ID, tool.RemoveCmd, tool.RemoveCommand())
		}
		if len(tool.Profiles) == 0 && !tool.Runtime {
			t.Errorf("tool %q has no profiles", tool.ID)
		}
		if tool.VersionRegex != "" {
			if _, err := regexp.Compile(tool.VersionRegex); err != nil {
				t.Errorf("tool %q has invalid version regex %q: %v", tool.ID, tool.VersionRegex, err)
			}
		}
		for _, profileID := range tool.Profiles {
			profile, ok := cat.ProfileByID(profileID)
			if !ok {
				t.Errorf("tool %q references missing profile %q", tool.ID, profileID)
				continue
			}
			if !contains(profile.Tools, tool.ID) {
				t.Errorf("profile %q does not contain tool %q", profileID, tool.ID)
			}
		}
	}

	for _, profile := range cat.Profiles {
		for _, toolID := range profile.Tools {
			tool, ok := cat.ToolByID(toolID)
			if !ok {
				t.Errorf("profile %q references missing tool %q", profile.ID, toolID)
				continue
			}
			if !contains(tool.Profiles, profile.ID) {
				t.Errorf("tool %q does not reference profile %q", toolID, profile.ID)
			}
		}
	}

	assertTool(t, cat, "codex", "OpenAI Codex CLI", "codex", "harnesses", domain.BackendMiseNPM, "@openai/codex")
	assertTool(t, cat, "antigravity-cli", "Antigravity CLI", "agy", "harnesses", domain.BackendVendor, "google-antigravity/antigravity-cli")
	assertTool(t, cat, "omp", "Oh My Pi", "omp", "harnesses", domain.BackendMiseGitHub, "can1357/oh-my-pi")
	assertTool(t, cat, "boardwalk", "Boardwalk", "boardwalk", "ai-tuis", domain.BackendMiseGitHub, "juanrubio/boardwalk")
	assertTool(t, cat, "trailmark", "Trailmark", "trailmark", "ai-tuis", domain.BackendMiseGitHub, "juanrubio/trailmark")
	assertTool(t, cat, "quotary", "Quotary", "quotary", "ai-tuis", domain.BackendMiseGitHub, "juanrubio/quotary")
	assertTool(t, cat, "openusage", "OpenUsage", "openusage", "ai-tuis", domain.BackendMiseGitHub, "janekbaraniewski/openusage")
	assertTool(t, cat, "synth-city", "Albiex Synth City TUI", "synth", "ai-tuis", domain.BackendMiseGitHub,
		`albiexai/synth-city[asset_pattern=synth-{darwin_os}-{amd64_arch},bin=synth]`)
	assertTool(t, cat, "tmux", "tmux", "tmux", "terminal", domain.BackendAPT, "tmux")
	assertTool(t, cat, "browser-use", "browser-use", "browser-use", "utilities", domain.BackendUV, "browser-use")

	quotary, _ := cat.ToolByID("quotary")
	if quotary.InstallCmd != "mise use --global github:juanrubio/quotary@latest" {
		t.Fatalf("quotary install command = %q", quotary.InstallCmd)
	}
	if !contains(quotary.Profiles, "desktop") {
		t.Fatalf("quotary profiles = %v", quotary.Profiles)
	}

	trailmark, _ := cat.ToolByID("trailmark")
	if trailmark.InstallCmd != "mise use --global github:juanrubio/trailmark@latest" {
		t.Fatalf("trailmark install command = %q", trailmark.InstallCmd)
	}
	for _, profile := range []string{"desktop", "server", "minimal"} {
		if !contains(trailmark.Profiles, profile) {
			t.Fatalf("trailmark profiles = %v, want %q", trailmark.Profiles, profile)
		}
	}

	tmux, _ := cat.ToolByID("tmux")
	if !tmux.Sudo {
		t.Fatal("tmux should require sudo")
	}
	if tmux.InstallCmd != "sudo apt-get install -y tmux" {
		t.Fatalf("tmux install command = %q", tmux.InstallCmd)
	}

	exported := catalog.ExportDefault()
	for _, id := range []string{"claude-code", "quotary", "tmux", "browser-use", "hcloud"} {
		if !strings.Contains(exported, `id = "`+id+`"`) {
			t.Errorf("exported default catalog missing %q", id)
		}
	}

	again, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Tools) != len(cat.Tools) {
		t.Fatal("default catalog is not deterministic")
	}
	for index := range cat.Tools {
		if again.Tools[index].ID != cat.Tools[index].ID {
			t.Fatalf("tool order changed at %d: %q != %q", index, again.Tools[index].ID, cat.Tools[index].ID)
		}
	}
}

// Recorded --version output of the personal tools, so a catalog
// version_regex drift against the real binaries fails here.
func TestPersonalToolsVersionRegex(t *testing.T) {
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	samples := map[string]string{
		"boardwalk":  "boardwalk version v0.6.0",
		"trailmark":  "trailmark version 0.7.1",
		"quotary":    "quotary version 0.5.0",
		"synth-city": "synth 4.5.0",
	}
	for id, output := range samples {
		tool, ok := cat.ToolByID(id)
		if !ok {
			t.Fatalf("tool %q missing", id)
		}
		if len(tool.VersionArgs) != 1 || tool.VersionArgs[0] != "--version" {
			t.Errorf("tool %q version args = %v", id, tool.VersionArgs)
		}
		re, err := regexp.Compile(tool.VersionRegex)
		if err != nil {
			t.Fatalf("tool %q version regex: %v", id, err)
		}
		match := re.FindStringSubmatch(output)
		if len(match) != 2 || match[1] == "" {
			t.Errorf("tool %q regex %q does not capture a version from %q", id, tool.VersionRegex, output)
		}
	}
}

// Recorded --version output of the real openusage binary (v0.26.1), so
// a catalog version_regex drift against upstream fails here.
func TestOpenUsageVersionRegex(t *testing.T) {
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := cat.ToolByID("openusage")
	if !ok {
		t.Fatal("tool \"openusage\" missing")
	}
	re, err := regexp.Compile(tool.VersionRegex)
	if err != nil {
		t.Fatalf("openusage version regex: %v", err)
	}
	match := re.FindStringSubmatch("openusage version 0.26.1")
	if len(match) != 2 || match[1] != "0.26.1" {
		t.Errorf("openusage regex %q does not capture 0.26.1 from the real --version output", tool.VersionRegex)
	}
}

func TestLoadFromBytesProductExample(t *testing.T) {
	user := `
[settings]
install_dir = "~/.local/bin"
auto_bootstrap_mise = true
github_token_from_gh = true

[[tools]]
id = "quotary"
backend = "source"
source_dir = "~/repos/quotary"
build_cmd = "go build -o ~/.local/bin/quotary ./cmd/quotary"

[[tools]]
id = "ttyd"
name = "ttyd"
category = "terminal"
binary = "ttyd"
backend = "mise:ubi"
package = "tsl0922/ttyd"
version_args = ["--version"]
version_regex = 'ttyd version ([0-9.]+)'
profiles = ["desktop", "server"]
description = "Share terminal sessions over the web"

[profiles.vps-worker]
name = "VPS Worker"
description = "Headless agent worker for Hetzner VPS"
tools = ["tmux", "gh", "claude-code", "codex", "openclaw", "boardwalk", "ripgrep", "jq"]
`
	cat, err := catalog.LoadFromBytes([]byte(user))
	if err != nil {
		t.Fatal(err)
	}

	if want := len(loadDefault(t).Tools) + 1; len(cat.Tools) != want {
		t.Fatalf("tools = %d, want %d (built-ins and ttyd)", len(cat.Tools), want)
	}
	if len(cat.Categories) != 5 {
		t.Fatalf("categories = %d, want 5", len(cat.Categories))
	}
	if len(cat.Profiles) != 5 {
		t.Fatalf("profiles = %d, want 5", len(cat.Profiles))
	}

	quotary, ok := cat.ToolByID("quotary")
	if !ok {
		t.Fatal("quotary missing")
	}
	if quotary.Backend != domain.BackendSource {
		t.Fatalf("quotary backend = %q", quotary.Backend)
	}
	if quotary.SourceDir != "~/repos/quotary" {
		t.Fatalf("quotary source dir = %q", quotary.SourceDir)
	}
	if quotary.BuildCmd != "go build -o ~/.local/bin/quotary ./cmd/quotary" {
		t.Fatalf("quotary build command = %q", quotary.BuildCmd)
	}
	if quotary.InstallCmd != quotary.BuildCmd {
		t.Fatalf("quotary install command = %q", quotary.InstallCmd)
	}
	if quotary.UpdateCmd != quotary.BuildCmd {
		t.Fatalf("quotary update command = %q", quotary.UpdateCmd)
	}
	if quotary.RemoveCmd != "rm -f ~/.local/bin/quotary" {
		t.Fatalf("quotary remove command = %q", quotary.RemoveCmd)
	}

	ttyd, ok := cat.ToolByID("ttyd")
	if !ok {
		t.Fatal("custom ttyd tool missing")
	}
	if ttyd.Name != "ttyd" || ttyd.Binary != "ttyd" || ttyd.CategoryID != "terminal" {
		t.Fatalf("ttyd fields = %#v", ttyd)
	}
	if ttyd.Backend != domain.BackendMiseGitHub || ttyd.Package != "tsl0922/ttyd" {
		t.Fatalf("ttyd backend/package = %q/%q", ttyd.Backend, ttyd.Package)
	}
	if ttyd.InstallCmd != "mise use --global github:tsl0922/ttyd@latest" {
		t.Fatalf("ttyd install command = %q", ttyd.InstallCmd)
	}
	if ttyd.UpdateCmd != "mise upgrade github:tsl0922/ttyd" {
		t.Fatalf("ttyd update command = %q", ttyd.UpdateCmd)
	}
	if ttyd.RemoveCmd != "mise unuse --global github:tsl0922/ttyd && mise prune --tools --yes github:tsl0922/ttyd" {
		t.Fatalf("ttyd remove command = %q", ttyd.RemoveCmd)
	}
	if len(ttyd.VersionArgs) != 1 || ttyd.VersionArgs[0] != "--version" {
		t.Fatalf("ttyd version args = %v", ttyd.VersionArgs)
	}
	if ttyd.VersionRegex != "ttyd version ([0-9.]+)" {
		t.Fatalf("ttyd version regex = %q", ttyd.VersionRegex)
	}
	if strings.Join(ttyd.Profiles, ",") != "desktop,server" {
		t.Fatalf("ttyd profiles = %v", ttyd.Profiles)
	}

	profile, ok := cat.ProfileByID("vps-worker")
	if !ok {
		t.Fatal("vps-worker profile missing")
	}
	if profile.Name != "VPS Worker" || profile.Short != "VPS Worker" {
		t.Fatalf("vps-worker name/short = %q/%q", profile.Name, profile.Short)
	}
	if profile.Description != "Headless agent worker for Hetzner VPS" {
		t.Fatalf("vps-worker description = %q", profile.Description)
	}
	if len(profile.Tools) != 8 {
		t.Fatalf("vps-worker tools = %v", profile.Tools)
	}
	for _, toolID := range profile.Tools {
		tool, ok := cat.ToolByID(toolID)
		if !ok {
			t.Fatalf("vps-worker references missing tool %q", toolID)
		}
		if !contains(tool.Profiles, "vps-worker") {
			t.Fatalf("tool %q does not include vps-worker: %v", toolID, tool.Profiles)
		}
	}

	desktop, _ := cat.ProfileByID("desktop")
	if !contains(desktop.Tools, "ttyd") {
		t.Fatal("ttyd should be added to the desktop profile")
	}
	server, _ := cat.ProfileByID("server")
	if !contains(server.Tools, "ttyd") {
		t.Fatal("ttyd should be added to the server profile")
	}
}

func TestDisabledBuiltInTool(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[[tools]]
id = "btop"
disabled = true
`))
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := cat.ToolByID("btop"); ok {
		t.Fatal("disabled btop should not be active")
	}
	if want := len(loadDefault(t).Tools) - 1; len(cat.Tools) != want {
		t.Fatalf("tools = %d, want %d (built-ins without btop)", len(cat.Tools), want)
	}

	for _, profileID := range []string{"desktop", "server"} {
		profile, _ := cat.ProfileByID(profileID)
		if contains(profile.Tools, "btop") {
			t.Fatalf("profile %q still contains disabled btop", profileID)
		}
	}
}

// TestOverrideOfRetiredTool covers user catalogs that still change or hide a
// tool that is no longer built in.
func TestOverrideOfRetiredTool(t *testing.T) {
	for _, override := range []string{"disabled = true", `version_request = "1.2.3"`, `profiles = ["minimal"]`, `binary = "other"`} {
		cat, err := catalog.LoadFromBytes([]byte("[[tools]]\nid = \"gemini-cli\"\n" + override + "\n"))
		if err != nil {
			t.Errorf("%s: %v", override, err)
			continue
		}
		if _, ok := cat.ToolByID("gemini-cli"); ok {
			t.Errorf("%s: the tool is back", override)
		}
	}

	cat, err := catalog.LoadFromBytes([]byte(`
[[tools]]
id = "gemini-cli"
binary = "gemini"
backend = "mise:npm"
package = "@google/gemini-cli"
profiles = ["minimal"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if tool, ok := cat.ToolByID("gemini-cli"); !ok || !slices.Contains(tool.Profiles, "minimal") {
		t.Errorf("a complete entry should add the tool, got %+v", tool)
	}

	for name, broken := range map[string]string{
		"an unknown tool":       "[[tools]]\nid = \"gemini-cil\"\ndisabled = true\n",
		"a replacement catalog": "[catalog]\nmode = \"replace\"\n[[tools]]\nid = \"gemini-cli\"\ndisabled = true\n",
	} {
		if _, err := catalog.LoadFromBytes([]byte(broken)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestCustomToolDefaultsAndCategory(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[[tools]]
id = "mytool"
binary = "mytool"
backend = "apt"
package = "mytool"
category = "security"
`))
	if err != nil {
		t.Fatal(err)
	}

	tool, ok := cat.ToolByID("mytool")
	if !ok {
		t.Fatal("custom tool missing")
	}
	if tool.Name != "mytool" {
		t.Fatalf("custom tool name = %q", tool.Name)
	}
	if tool.CategoryID != "security" {
		t.Fatalf("custom tool category = %q", tool.CategoryID)
	}
	if !tool.Sudo {
		t.Fatal("apt custom tool should default to sudo")
	}
	if tool.InstallCmd != "sudo apt-get install -y mytool" {
		t.Fatalf("custom install command = %q", tool.InstallCmd)
	}
	if tool.UpdateCmd != "sudo apt-get install --only-upgrade -y mytool" {
		t.Fatalf("custom update command = %q", tool.UpdateCmd)
	}
	if tool.RemoveCmd != "sudo apt-get remove -y mytool" {
		t.Fatalf("custom remove command = %q", tool.RemoveCmd)
	}

	if len(cat.Categories) != 6 {
		t.Fatalf("categories = %d, want 6", len(cat.Categories))
	}
	category := cat.Categories[5]
	if category.ID != "security" || category.Num != 6 || category.Title != "SECURITY" {
		t.Fatalf("custom category = %#v", category)
	}

	plain, err := catalog.LoadFromBytes([]byte(`
[[tools]]
id = "plain"
binary = "plain"
backend = "mise:ubi"
package = "owner/plain"
`))
	if err != nil {
		t.Fatal(err)
	}
	plainTool, _ := plain.ToolByID("plain")
	if plainTool.CategoryID != "utilities" {
		t.Fatalf("plain tool category = %q", plainTool.CategoryID)
	}
}

func TestSettingsOnlyOverrideSpecifiedFields(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[settings]
auto_bootstrap_mise = false
`))
	if err != nil {
		t.Fatal(err)
	}
	if cat.Settings.InstallDir != domain.DefaultInstallDir {
		t.Fatalf("install dir = %q", cat.Settings.InstallDir)
	}
	if cat.Settings.AutoBootstrapMise {
		t.Fatal("auto_bootstrap_mise should be false")
	}
	if !cat.Settings.GitHubTokenFromGH {
		t.Fatal("github_token_from_gh should retain its default")
	}
	if !cat.Settings.SelfUpdateCheck {
		t.Fatal("self_update_check should retain its default")
	}

	cat, err = catalog.LoadFromBytes([]byte(`
[settings]
install_dir = "~/bin"
github_token_from_gh = false
self_update_check = false
`))
	if err != nil {
		t.Fatal(err)
	}
	if cat.Settings.InstallDir != "~/bin" {
		t.Fatalf("install dir = %q", cat.Settings.InstallDir)
	}
	if !cat.Settings.AutoBootstrapMise {
		t.Fatal("auto_bootstrap_mise should retain its default")
	}
	if cat.Settings.GitHubTokenFromGH {
		t.Fatal("github_token_from_gh should be false")
	}
	if cat.Settings.SelfUpdateCheck {
		t.Fatal("self_update_check should be false")
	}
}

func TestProfilesArrayAndMembershipSync(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[[profiles]]
id = "vps"
name = "VPS Worker"
short = "VPS"
description = "Remote worker"
tools = ["tmux", "gh"]
`))
	if err != nil {
		t.Fatal(err)
	}

	profile, ok := cat.ProfileByID("vps")
	if !ok {
		t.Fatal("vps profile missing")
	}
	if len(profile.Tools) != 2 {
		t.Fatalf("vps tools = %v", profile.Tools)
	}
	for _, toolID := range []string{"tmux", "gh"} {
		tool, _ := cat.ToolByID(toolID)
		if !contains(tool.Profiles, "vps") {
			t.Fatalf("tool %q missing vps membership: %v", toolID, tool.Profiles)
		}
	}
}

func TestExistingProfileOverrideReplacesTools(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[profiles.desktop]
name = "Desktop Only"
tools = ["tmux", "gh"]
`))
	if err != nil {
		t.Fatal(err)
	}

	desktop, _ := cat.ProfileByID("desktop")
	if strings.Join(desktop.Tools, ",") != "tmux,gh" {
		t.Fatalf("desktop tools = %v", desktop.Tools)
	}
	if desktop.Name != "Desktop Only" || desktop.Short != "Desktop Only" {
		t.Fatalf("desktop name/short = %q/%q", desktop.Name, desktop.Short)
	}

	codex, _ := cat.ToolByID("codex")
	if contains(codex.Profiles, "desktop") {
		t.Fatalf("codex should no longer be in desktop: %v", codex.Profiles)
	}
	tmux, _ := cat.ToolByID("tmux")
	if !contains(tmux.Profiles, "desktop") {
		t.Fatalf("tmux should be in desktop: %v", tmux.Profiles)
	}
}

func TestToolProfilesOverrideUpdatesProfileMembership(t *testing.T) {
	cat, err := catalog.LoadFromBytes([]byte(`
[[tools]]
id = "glow"
profiles = ["server"]
`))
	if err != nil {
		t.Fatal(err)
	}

	glow, _ := cat.ToolByID("glow")
	if strings.Join(glow.Profiles, ",") != "server" {
		t.Fatalf("glow profiles = %v", glow.Profiles)
	}
	desktop, _ := cat.ProfileByID("desktop")
	if contains(desktop.Tools, "glow") {
		t.Fatal("glow should be removed from desktop")
	}
	server, _ := cat.ProfileByID("server")
	if !contains(server.Tools, "glow") {
		t.Fatal("glow should be added to server")
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		toml string
		want string
	}{
		{
			name: "unknown backend",
			toml: "[[tools]]\nid = \"x\"\nbinary = \"x\"\nbackend = \"bogus\"\n",
			want: "invalid backend",
		},
		{
			name: "missing binary",
			toml: "[[tools]]\nid = \"x\"\nbackend = \"mise:ubi\"\n",
			want: "binary",
		},
		{
			name: "missing id",
			toml: "[[tools]]\nbinary = \"x\"\nbackend = \"mise:ubi\"\n",
			want: "id",
		},
		{
			name: "duplicate tool ids",
			toml: "[[tools]]\nid = \"x\"\nbinary = \"x\"\nbackend = \"mise:ubi\"\n\n[[tools]]\nid = \"x\"\nbinary = \"y\"\nbackend = \"mise:ubi\"\n",
			want: "duplicate tool id",
		},
		{
			name: "invalid built-in backend override",
			toml: "[[tools]]\nid = \"codex\"\nbackend = \"bogus\"\n",
			want: "invalid backend",
		},
		{
			name: "empty binary override",
			toml: "[[tools]]\nid = \"codex\"\nbinary = \"\"\n",
			want: "binary",
		},
		{
			name: "malformed toml",
			toml: "[settings\n",
			want: "parse user catalog",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := catalog.LoadFromBytes([]byte(test.toml))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want substring %q", err, test.want)
			}
		})
	}
}

func TestLoadFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.toml")
	content := "[[tools]]\nid = \"local\"\nbinary = \"local\"\nbackend = \"source\"\nsource_dir = \"~/repos/local\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cat, err := catalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := cat.ToolByID("local")
	if !ok {
		t.Fatal("local tool missing")
	}
	if tool.InstallCmd != "go -C ~/repos/local build -o ~/.local/bin/local ./cmd/local" {
		t.Fatalf("local install command = %q", tool.InstallCmd)
	}

	if _, err := catalog.Load(filepath.Join(dir, "missing.toml")); err == nil {
		t.Fatal("expected an error for a missing catalog file")
	}
}

func TestLoadFromEmptyBytes(t *testing.T) {
	cat, err := catalog.LoadFromBytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := len(loadDefault(t).Tools); len(cat.Tools) != want {
		t.Fatalf("tools = %d, want %d", len(cat.Tools), want)
	}
}

func TestLoadUsesDefaultUserCatalogWhenPresent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cat, err := catalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if want := len(loadDefault(t).Tools); len(cat.Tools) != want {
		t.Fatalf("tools without user catalog = %d, want %d", len(cat.Tools), want)
	}

	dir := filepath.Join(home, ".config", "outfitter")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	content := "[[tools]]\nid = \"home-tool\"\nbinary = \"home-tool\"\nbackend = \"mise:ubi\"\npackage = \"owner/home-tool\"\n"
	if err := os.WriteFile(filepath.Join(dir, "catalog.toml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cat, err = catalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cat.ToolByID("home-tool"); !ok {
		t.Fatal("default user catalog was not loaded")
	}
}

// loadDefault returns the embedded catalog, whose tools TestLoadDefault pins.
func loadDefault(t *testing.T) *catalog.Catalog {
	t.Helper()
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func toolIDs(tools []domain.Tool) []string {
	ids := make([]string, 0, len(tools))
	for _, tool := range tools {
		ids = append(ids, tool.ID)
	}
	return ids
}

// assertProfilesMatchSource compares the loaded profiles with the lists in the
// TOML source. A tool's own profiles field overrides those lists on load, so a
// tool that is missing from one of the two places would change a profile
// without any error.
func assertProfilesMatchSource(t *testing.T, cat *catalog.Catalog) {
	t.Helper()
	var source struct {
		Profiles []struct {
			ID    string   `toml:"id"`
			Tools []string `toml:"tools"`
		} `toml:"profiles"`
	}
	if err := toml.Unmarshal([]byte(catalog.ExportDefault()), &source); err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"desktop", "server", "harnesses", "minimal"}
	if len(source.Profiles) != len(wantIDs) || len(cat.Profiles) != len(wantIDs) {
		t.Fatalf("profiles = %d loaded, %d in the source, want %v", len(cat.Profiles), len(source.Profiles), wantIDs)
	}
	for index, want := range source.Profiles {
		got := cat.Profiles[index]
		if got.ID != wantIDs[index] || got.ID != want.ID {
			t.Errorf("profile %d = %q, source has %q, want %q", index, got.ID, want.ID, wantIDs[index])
		}
		if len(want.Tools) == 0 || !slices.Equal(got.Tools, want.Tools) {
			t.Errorf("profile %q tools = %v, source lists %v", got.ID, got.Tools, want.Tools)
		}
	}
}

func assertTool(
	t *testing.T,
	cat *catalog.Catalog,
	id, name, binary, category string,
	backend domain.BackendType,
	pkg string,
) {
	t.Helper()
	tool, ok := cat.ToolByID(id)
	if !ok {
		t.Fatalf("tool %q missing", id)
	}
	if tool.Name != name || tool.Binary != binary || tool.CategoryID != category {
		t.Errorf("tool %q = name %q binary %q category %q", id, tool.Name, tool.Binary, tool.CategoryID)
	}
	if tool.Backend != backend || tool.Package != pkg {
		t.Errorf("tool %q backend/package = %q/%q, want %q/%q", id, tool.Backend, tool.Package, backend, pkg)
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestDefaultCatalogHasRuntimes(t *testing.T) {
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"node": "lts", "uv": "latest"}
	for id, request := range want {
		var found *domain.Tool
		for index := range cat.Tools {
			if cat.Tools[index].ID == id {
				found = &cat.Tools[index]
			}
		}
		if found == nil {
			t.Fatalf("runtime %q missing from default catalog", id)
		}
		if !found.Runtime || found.VersionRequest != request || found.CategoryID != "runtimes" {
			t.Errorf("%s = %#v, want runtime in category runtimes with request %q", id, *found, request)
		}
		if found.Backend != domain.BackendMiseGitHub || found.Package != id {
			t.Errorf("%s backend/package = %q/%q, want mise:github/%s", id, found.Backend, found.Package, id)
		}
		if len(found.Profiles) != 0 {
			t.Errorf("%s profiles = %v, want none", id, found.Profiles)
		}
	}
	for _, profile := range cat.Profiles {
		for _, id := range profile.Tools {
			if domain.IsRuntimeID(id) {
				t.Errorf("profile %q lists runtime %q", profile.ID, id)
			}
		}
	}
}

func TestUserCatalogRejectsRuntimeMisuse(t *testing.T) {
	tests := []struct {
		name string
		toml string
		want string
	}{
		{
			name: "runtime flag on custom tool",
			toml: "[[tools]]\nid = \"mytool\"\nbinary = \"mytool\"\nbackend = \"mise:ubi\"\npackage = \"a/b\"\nruntime = true\n",
			want: "runtime",
		},
		{
			name: "runtime added to profile",
			toml: "[[tools]]\nid = \"node\"\nprofiles = [\"minimal\"]\n",
			want: "runtime",
		},
		{
			name: "runtime listed in profile tools",
			toml: "[[profiles]]\nid = \"minimal\"\ntools = [\"node\", \"fzf\"]\n",
			want: "runtime",
		},
		{
			name: "unknown key still rejected",
			toml: "[catalog]\nschema = 1\n\n[[tools]]\nid = \"node\"\nbogus = 1\n",
			want: "unknown key",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := catalog.LoadFromBytes([]byte(test.toml))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want substring %q", err, test.want)
			}
		})
	}
}
