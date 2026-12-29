// Command release builds and publishes an Outfitter release. The Makefile
// targets release-build and release run it; CONTRIBUTING.md has the steps.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/juanrubio/outfitter/internal/domain"
	"github.com/juanrubio/outfitter/internal/engine"
)

const versionVariable = "github.com/juanrubio/outfitter/internal/cli.Version"

var (
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	platforms      = []struct{ goos, goarch string }{
		{"linux", "amd64"},
		{"linux", "arm64"},
		{"darwin", "amd64"},
		{"darwin", "arm64"},
	}
)

// release is one release attempt. The functions are injectable so tests never
// build, tag, or publish anything.
type release struct {
	version string // without a leading v
	notes   string // path of the release notes
	dist    string // directory that receives the assets
	goos    string
	goarch  string
	run     func(dir string, env []string, name string, args ...string) error
	output  func(name string, args ...string) (string, error)
	log     io.Writer
}

func main() {
	usage := errors.New("usage: release build VERSION | release publish VERSION NOTES")
	args := os.Args[1:]
	if len(args) < 2 {
		fail(usage)
	}
	r := &release{
		version: args[1],
		dist:    filepath.Join("dist", args[1]),
		goos:    runtime.GOOS,
		goarch:  runtime.GOARCH,
		run:     runCommand,
		output:  commandOutput,
		log:     os.Stdout,
	}
	switch {
	case args[0] == "build" && len(args) == 2:
		fail(r.build())
	case args[0] == "publish" && len(args) == 3:
		r.notes = args[2]
		fail(r.publish())
	default:
		fail(usage)
	}
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func (r *release) tag() string { return "v" + r.version }

// build checks the tree, runs the checks, and builds and verifies the assets.
// It publishes nothing.
func (r *release) build() error {
	commit, err := r.checkTree()
	if err != nil {
		return err
	}
	return r.buildAssets(commit)
}

// publish does everything build does, then tags, releases, and checks the
// published files. All refusals come before the first change.
func (r *release) publish() error {
	commit, err := r.checkTree()
	if err != nil {
		return err
	}
	if err := r.checkPublishable(); err != nil {
		return err
	}
	if err := r.buildAssets(commit); err != nil {
		return err
	}

	r.step("Tagging %s", r.tag())
	if err := r.run("", nil, "git", "tag", "-a", r.tag(), "-m", "Outfitter "+r.version, commit); err != nil {
		return fmt.Errorf("create tag: %w", err)
	}
	if err := r.run("", nil, "git", "push", "origin", "refs/tags/"+r.tag()); err != nil {
		return r.undo(fmt.Errorf("push tag: %w", err))
	}

	r.step("Publishing %s", r.tag())
	create := append([]string{
		"release", "create", r.tag(), "--repo", engine.SelfRepo, "--verify-tag",
		"--title", "Outfitter " + r.version, "--notes-file", r.notes,
	}, r.assetPaths()...)
	if err := r.run("", nil, "gh", create...); err != nil {
		return r.undo(fmt.Errorf("publish: %w", err))
	}
	if err := r.verifyPublished(); err != nil {
		return r.undo(fmt.Errorf("the release is public but did not pass the check, and installed copies may already be offered it: %w", err))
	}
	r.step("Released %s", r.tag())
	return nil
}

// undo adds the commands that take back a release that failed halfway. Each one
// is harmless when the step it reverts did not happen.
func (r *release) undo(err error) error {
	return fmt.Errorf(`%w

Take back whatever was published before trying again:
  gh release delete %[2]s --repo %[3]s --yes
  git push origin :refs/tags/%[2]s
  git tag -d %[2]s
If anyone may have installed it, release the fix as a new version instead`, err, r.tag(), engine.SelfRepo)
}

// checkTree refuses anything but a clean master that is already on GitHub, and
// returns its commit.
func (r *release) checkTree() (string, error) {
	switch {
	case r.version == "":
		return "", errors.New("VERSION is missing, for example VERSION=0.6.10")
	case strings.HasPrefix(r.version, "v"):
		return "", fmt.Errorf("give the version without a v: %s", strings.TrimPrefix(r.version, "v"))
	case !versionPattern.MatchString(r.version):
		return "", fmt.Errorf("version %q is not of the form x.y.z", r.version)
	}
	branch, err := r.output("git", "branch", "--show-current")
	if err != nil {
		return "", err
	}
	if branch != "master" {
		return "", fmt.Errorf("releases are made from master, not %q", branch)
	}
	// Name the untracked files too: status.showUntrackedFiles can hide them.
	changes, err := r.output("git", "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	if changes != "" {
		return "", fmt.Errorf("there are uncommitted changes:\n%s", changes)
	}
	if err := r.run("", nil, "git", "fetch", "--quiet", "--tags", "origin", "master"); err != nil {
		return "", fmt.Errorf("fetch origin: %w", err)
	}
	head, err := r.output("git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	remote, err := r.output("git", "rev-parse", "origin/master")
	if err != nil {
		return "", err
	}
	if head != remote {
		return "", errors.New("master and origin/master differ; push or pull first")
	}
	return head, nil
}

// checkPublishable refuses a version that exists or is not the newest, missing
// notes, and a GitHub CLI that cannot publish.
func (r *release) checkPublishable() error {
	if r.notes == "" {
		return errors.New("NOTES is missing, for example NOTES=notes.md")
	}
	notes, err := os.ReadFile(r.notes)
	if err != nil {
		return fmt.Errorf("read release notes: %w", err)
	}
	if strings.TrimSpace(string(notes)) == "" {
		return fmt.Errorf("the notes file %s is empty", r.notes)
	}
	remote, err := r.output("git", "ls-remote", "--tags", "origin", "refs/tags/"+r.tag())
	if err != nil {
		return err
	}
	if remote != "" {
		return fmt.Errorf("tag %s already exists", r.tag())
	}
	tags, err := r.output("git", "tag", "--list", "v*")
	if err != nil {
		return err
	}
	latest := r.version
	for _, tag := range strings.Fields(tags) {
		if tag == r.tag() {
			return fmt.Errorf("tag %s already exists", tag)
		}
		version := strings.TrimPrefix(tag, "v")
		if versionPattern.MatchString(version) && domain.CompareVersions(version, latest) > 0 {
			latest = version
		}
	}
	// Installed copies only ever move to a higher version.
	if latest != r.version {
		return fmt.Errorf("version %s is not newer than v%s", r.version, latest)
	}
	if err := r.run("", nil, "gh", "auth", "status"); err != nil {
		return fmt.Errorf("gh cannot publish: %w", err)
	}
	return nil
}

// goSettings keeps the caller's Go configuration out of the checks and the
// binaries. GOFLAGS can skip tests, and GOAMD64 can require a newer CPU.
var goSettings = []string{
	"GOENV=off", "GOWORK=off", "GOFLAGS=-mod=readonly", "GOEXPERIMENT=", "GOAMD64=v1", "GOARM64=v8.0",
}

// buildAssets checks and builds commit in a worktree of its own, so that edits
// made in the working tree meanwhile cannot reach the binaries.
func (r *release) buildAssets(commit string) (err error) {
	temporary, err := os.MkdirTemp("", "outfitter-release-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(temporary) }()
	source := filepath.Join(temporary, "source")
	if err := r.run("", nil, "git", "worktree", "add", "--detach", source, commit); err != nil {
		return fmt.Errorf("check out %s: %w", commit, err)
	}
	defer func() {
		if removeErr := r.run("", nil, "git", "worktree", "remove", "--force", source); err == nil && removeErr != nil {
			err = fmt.Errorf("remove the temporary worktree: %w", removeErr)
		}
	}()

	r.step("Running make check race")
	if err := r.run(source, goSettings, "make", "check", "race"); err != nil {
		return fmt.Errorf("make check race: %w", err)
	}
	dist, err := filepath.Abs(r.dist)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dist); err != nil {
		return err
	}
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	var sums strings.Builder
	for _, platform := range platforms {
		name := engine.ReleaseAssetName(r.version, platform.goos, platform.goarch)
		r.step("Building %s", name)
		env := append(slices.Clone(goSettings), "CGO_ENABLED=0", "GOOS="+platform.goos, "GOARCH="+platform.goarch)
		path := filepath.Join(dist, name)
		if err := r.run(source, env, "go", "build", "-trimpath",
			"-ldflags", "-s -w -X "+versionVariable+"="+r.version, "-o", path, "./cmd/outfitter"); err != nil {
			return fmt.Errorf("build %s: %w", name, err)
		}
		digest, err := fileDigest(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%s  %s\n", digest, name)
	}
	if err := os.WriteFile(filepath.Join(dist, engine.ReleaseChecksumsName), []byte(sums.String()), 0o644); err != nil {
		return err
	}
	return r.checkHostBinary(dist)
}

// checkHostBinary runs the binary built for this machine, the only one it can.
func (r *release) checkHostBinary(dist string) error {
	path := filepath.Join(dist, engine.ReleaseAssetName(r.version, r.goos, r.goarch))
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("no release binary for this machine (%s/%s) to check", r.goos, r.goarch)
	}
	got, err := r.output(path, "--version")
	if err != nil {
		return err
	}
	if want := "outfitter version " + r.version; got != want {
		return fmt.Errorf("the built binary reports %q, want %q", got, want)
	}
	r.step("Built %s", r.dist)
	return nil
}

// verifyPublished downloads the release and checks every file as self-update
// will, and the checksums against the ones just built.
func (r *release) verifyPublished() error {
	r.step("Checking the published files")
	dir, err := os.MkdirTemp("", "outfitter-release-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := r.run("", nil, "gh", "release", "download", r.tag(), "--repo", engine.SelfRepo, "--dir", dir); err != nil {
		return fmt.Errorf("download: %w", err)
	}
	built, err := os.ReadFile(filepath.Join(r.dist, engine.ReleaseChecksumsName))
	if err != nil {
		return err
	}
	sums, err := os.ReadFile(filepath.Join(dir, engine.ReleaseChecksumsName))
	if err != nil {
		return err
	}
	if !bytes.Equal(built, sums) {
		return fmt.Errorf("%s is not the file that was built", engine.ReleaseChecksumsName)
	}
	for _, platform := range platforms {
		name := engine.ReleaseAssetName(r.version, platform.goos, platform.goarch)
		want, err := engine.ReleaseChecksum(sums, name)
		if err != nil {
			return err
		}
		got, err := fileDigest(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s does not match %s", name, engine.ReleaseChecksumsName)
		}
	}
	return nil
}

func (r *release) assetPaths() []string {
	paths := make([]string, 0, len(platforms)+1)
	for _, platform := range platforms {
		paths = append(paths, filepath.Join(r.dist, engine.ReleaseAssetName(r.version, platform.goos, platform.goarch)))
	}
	return append(paths, filepath.Join(r.dist, engine.ReleaseChecksumsName))
}

func (r *release) step(format string, args ...any) {
	_, _ = fmt.Fprintf(r.log, "==> "+format+"\n", args...)
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func runCommand(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...) //nolint:gosec // fixed programs; the version is validated first
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func commandOutput(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) //nolint:gosec // fixed programs and the binary just built
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}
