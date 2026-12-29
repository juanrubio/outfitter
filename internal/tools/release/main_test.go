package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/engine"
)

const headSHA = "8f8d8a58091468ad2b380a25e7c1a2269569f411"

// fakeHost answers every command a release runs, so no test builds, tags or
// publishes anything. calls records the commands that would have run.
type fakeHost struct {
	t       *testing.T
	calls   []string
	envs    map[string][]string
	dirs    map[string]string
	answers map[string]string // query command → output
	fail    map[string]error  // command prefix → error
	// published holds what "gh release download" returns, by asset name.
	published map[string][]byte
	corrupt   func(name string, data []byte) []byte
}

func newFakeHost(t *testing.T) *fakeHost {
	return &fakeHost{
		t:    t,
		envs: map[string][]string{},
		dirs: map[string]string{},
		answers: map[string]string{
			"git branch --show-current":                     "master",
			"git status --porcelain --untracked-files=all":  "",
			"git rev-parse HEAD":                            headSHA,
			"git rev-parse origin/master":                   headSHA,
			"git tag --list v*":                             "v0.6.8\nv0.6.9\nv0.5.0",
			"git ls-remote --tags origin refs/tags/v0.6.10": "",
		},
		fail:      map[string]error{},
		published: map[string][]byte{},
	}
}

func (h *fakeHost) run(dir string, env []string, name string, args ...string) error {
	command := strings.Join(append([]string{name}, args...), " ")
	h.calls = append(h.calls, command)
	h.envs[command], h.dirs[command] = env, dir
	for prefix, err := range h.fail {
		if strings.HasPrefix(command, prefix) {
			return err
		}
	}
	switch {
	case name == "go" && args[0] == "build":
		out := args[slices.Index(args, "-o")+1]
		return os.WriteFile(out, []byte("binary "+filepath.Base(out)), 0o755)
	case strings.HasPrefix(command, "gh release create"):
		for _, arg := range args {
			if strings.HasPrefix(filepath.Base(arg), "outfitter_") || filepath.Base(arg) == "SHA256SUMS" {
				data, err := os.ReadFile(arg)
				if err != nil {
					h.t.Errorf("asset passed to gh is missing: %v", err)
				}
				h.published[filepath.Base(arg)] = data
			}
		}
	case strings.HasPrefix(command, "gh release download"):
		dir := args[slices.Index(args, "--dir")+1]
		for name, data := range h.published {
			if h.corrupt != nil {
				data = h.corrupt(name, data)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				h.t.Fatal(err)
			}
		}
	}
	return nil
}

func (h *fakeHost) output(name string, args ...string) (string, error) {
	command := strings.Join(append([]string{name}, args...), " ")
	if strings.HasSuffix(command, " --version") {
		return h.answers["--version"], nil
	}
	answer, ok := h.answers[command]
	if !ok {
		return "", errors.New("unexpected query: " + command)
	}
	return answer, nil
}

func (h *fakeHost) ran(prefix string) bool {
	return slices.ContainsFunc(h.calls, func(call string) bool { return strings.HasPrefix(call, prefix) })
}

func testRelease(t *testing.T, host *fakeHost) *release {
	t.Helper()
	notes := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(notes, []byte("Outfitter 0.6.10 fixes things.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := host.answers["--version"]; !ok {
		host.answers["--version"] = "outfitter version 0.6.10"
	}
	return &release{
		version: "0.6.10", notes: notes, dist: filepath.Join(t.TempDir(), "dist"),
		goos: "linux", goarch: "amd64",
		run: host.run, output: host.output, log: io.Discard,
	}
}

func TestBuildProducesTheAssetsSelfUpdateLooksFor(t *testing.T) {
	host := newFakeHost(t)
	r := testRelease(t, host)
	if err := r.build(); err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(r.dist, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	for _, asset := range []string{
		"outfitter_0.6.10_linux_amd64", "outfitter_0.6.10_linux_arm64",
		"outfitter_0.6.10_darwin_amd64", "outfitter_0.6.10_darwin_arm64",
	} {
		if _, err := os.Stat(filepath.Join(r.dist, asset)); err != nil {
			t.Errorf("asset not built: %v", err)
		}
		if _, err := engine.ReleaseChecksum(sums, asset); err != nil {
			t.Errorf("self-update cannot verify %s: %v", asset, err)
		}
	}

	if !host.ran("make check race") {
		t.Errorf("checks did not run: %v", host.calls)
	}
	for command, env := range host.envs {
		if !strings.HasPrefix(command, "go build") {
			continue
		}
		if !slices.Contains(env, "CGO_ENABLED=0") {
			t.Errorf("%q built with cgo: %v", command, env)
		}
		if !slices.Contains(env, "GOAMD64=v1") {
			t.Errorf("%q can need a newer CPU than users have: %v", command, env)
		}
		if !strings.Contains(command, "-X github.com/juanrubio/outfitter/internal/cli.Version=0.6.10") {
			t.Errorf("%q does not stamp the version", command)
		}
		if strings.HasSuffix(command, "darwin_arm64 ./cmd/outfitter") &&
			(!slices.Contains(env, "GOOS=darwin") || !slices.Contains(env, "GOARCH=arm64")) {
			t.Errorf("%q built for the wrong platform: %v", command, env)
		}
	}
	for _, forbidden := range []string{"git tag", "git push", "gh "} {
		if host.ran(forbidden) {
			t.Errorf("release-build ran %q: %v", forbidden, host.calls)
		}
	}
}

func TestBuildDropsLeftoversFromAnEarlierAttempt(t *testing.T) {
	r := testRelease(t, newFakeHost(t))
	stale := filepath.Join(r.dist, "outfitter_0.6.9_linux_amd64")
	if err := os.MkdirAll(r.dist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.build(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("a stale asset is still in the release directory")
	}
}

func TestPublishTagsThenReleasesThenVerifies(t *testing.T) {
	host := newFakeHost(t)
	r := testRelease(t, host)
	if err := r.publish(); err != nil {
		t.Fatal(err)
	}
	next := 0
	for _, want := range []string{
		"make check race",
		"go build",
		"git tag -a v0.6.10 -m Outfitter 0.6.10 " + headSHA,
		"git push origin refs/tags/v0.6.10",
		"gh release create v0.6.10",
		"gh release download v0.6.10",
	} {
		offset := slices.IndexFunc(host.calls[next:], func(call string) bool { return strings.HasPrefix(call, want) })
		if offset < 0 {
			t.Fatalf("%q did not run after the steps before it: %v", want, host.calls)
		}
		next += offset + 1
	}
	create := host.calls[slices.IndexFunc(host.calls, func(c string) bool { return strings.HasPrefix(c, "gh release create") })]
	for _, want := range []string{"--verify-tag", "--title Outfitter 0.6.10", "--notes-file " + r.notes} {
		if !strings.Contains(create, want) {
			t.Errorf("%q is missing %q", create, want)
		}
	}
	if len(host.published) != 5 {
		t.Errorf("published %d files, want four binaries and SHA256SUMS", len(host.published))
	}
}

func TestPublishRefusesBeforeChangingAnything(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*fakeHost, *release)
		want  string
	}{
		{"dirty tree", func(h *fakeHost, _ *release) {
			h.answers["git status --porcelain --untracked-files=all"] = " M README.md"
		}, "uncommitted"},
		{"another branch", func(h *fakeHost, _ *release) { h.answers["git branch --show-current"] = "fix/x" }, "master"},
		{"unpushed commits", func(h *fakeHost, _ *release) { h.answers["git rev-parse origin/master"] = "a0b7631" }, "origin/master"},
		{"local tag exists", func(h *fakeHost, _ *release) { h.answers["git tag --list v*"] = "v0.6.10" }, "already exists"},
		{"older than the latest release", func(h *fakeHost, _ *release) { h.answers["git tag --list v*"] = "v0.6.11\nv0.7.0\nv0.6.9" }, "not newer than v0.7.0"},
		{"remote tag exists", func(h *fakeHost, _ *release) {
			h.answers["git ls-remote --tags origin refs/tags/v0.6.10"] = headSHA + "\trefs/tags/v0.6.10"
		}, "already exists"},
		{"no notes given", func(_ *fakeHost, r *release) { r.notes = "" }, "NOTES"},
		{"notes file missing", func(_ *fakeHost, r *release) { r.notes += ".missing" }, "notes"},
		{"notes file empty", func(h *fakeHost, r *release) {
			if err := os.WriteFile(r.notes, []byte(" \n"), 0o644); err != nil {
				h.t.Fatal(err)
			}
		}, "empty"},
		{"version with a v", func(_ *fakeHost, r *release) { r.version = "v0.6.10" }, "without a v"},
		{"no version", func(_ *fakeHost, r *release) { r.version = "" }, "VERSION"},
		{"gh not signed in", func(h *fakeHost, _ *release) { h.fail["gh auth status"] = errors.New("not logged in") }, "gh"},
		{"checks fail", func(h *fakeHost, _ *release) { h.fail["make check"] = errors.New("exit status 2") }, "make check race"},
		{"a build fails", func(h *fakeHost, _ *release) { h.fail["go build"] = errors.New("exit status 1") }, "build"},
		{"the binary reports another version", func(h *fakeHost, _ *release) { h.answers["--version"] = "outfitter version dev" }, "0.6.10"},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := newFakeHost(t)
			r := testRelease(t, host)
			test.setup(host, r)
			err := r.publish()
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want it to mention %q", err, test.want)
			}
			for _, forbidden := range []string{"git tag", "git push", "gh release"} {
				if host.ran(forbidden) {
					t.Fatalf("%q ran although the release was refused: %v", forbidden, host.calls)
				}
			}
		})
	}
}

// TestChecksAndBuildsUseTheTaggedCommit covers edits made in the working tree
// while the checks run: they must not reach the binaries.
func TestChecksAndBuildsUseTheTaggedCommit(t *testing.T) {
	host := newFakeHost(t)
	if err := testRelease(t, host).publish(); err != nil {
		t.Fatal(err)
	}
	source := ""
	for command := range host.dirs {
		if rest, ok := strings.CutPrefix(command, "git worktree add --detach "); ok {
			dir, commit, _ := strings.Cut(rest, " ")
			if commit != headSHA {
				t.Errorf("worktree is at %q, want the tagged commit", commit)
			}
			source = dir
		}
	}
	if source == "" {
		t.Fatalf("no separate worktree was made: %v", host.calls)
	}
	for command, dir := range host.dirs {
		if (strings.HasPrefix(command, "go build") || strings.HasPrefix(command, "make ")) && dir != source {
			t.Errorf("%q ran in %q, want %q", command, dir, source)
		}
		if strings.HasPrefix(command, "make ") && !slices.Contains(host.envs[command], "GOFLAGS=-mod=readonly") {
			t.Errorf("%q inherits GOFLAGS, which can skip tests: %v", command, host.envs[command])
		}
	}
	if !host.ran("git worktree remove --force " + source) {
		t.Errorf("the worktree was left behind: %v", host.calls)
	}
}

func TestFailuresAfterTheTagSayHowToUndoIt(t *testing.T) {
	const name = "outfitter_0.6.10_darwin_amd64"
	for _, test := range []struct {
		name  string
		setup func(*fakeHost)
		want  string
	}{
		{"push fails", func(h *fakeHost) { h.fail["git push"] = errors.New("rejected") }, "rejected"},
		{"release fails", func(h *fakeHost) { h.fail["gh release create"] = errors.New("HTTP 502") }, "HTTP 502"},
		{"download fails", func(h *fakeHost) { h.fail["gh release download"] = errors.New("HTTP 503") }, "HTTP 503"},
		{"a published file is corrupt", func(h *fakeHost) {
			h.corrupt = func(asset string, data []byte) []byte {
				if asset == name {
					return []byte("truncated")
				}
				return data
			}
		}, name},
		{"other files were published consistently", func(h *fakeHost) {
			h.corrupt = func(asset string, data []byte) []byte {
				if asset == "SHA256SUMS" {
					return append(data, '\n')
				}
				return data
			}
		}, "SHA256SUMS"},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := newFakeHost(t)
			test.setup(host)
			err := testRelease(t, host).publish()
			if err == nil {
				t.Fatal("publish succeeded")
			}
			for _, want := range []string{
				test.want,
				"gh release delete v0.6.10 --repo juanrubio/outfitter --yes",
				"git push origin :refs/tags/v0.6.10",
				"git tag -d v0.6.10",
			} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error does not mention %q:\n%v", want, err)
				}
			}
		})
	}
}

func TestGitHubCommandsNameTheRepository(t *testing.T) {
	host := newFakeHost(t)
	if err := testRelease(t, host).publish(); err != nil {
		t.Fatal(err)
	}
	for _, call := range host.calls {
		if strings.HasPrefix(call, "gh release") && !strings.Contains(call, "--repo juanrubio/outfitter") {
			t.Errorf("%q depends on gh's default repository", call)
		}
	}
}
