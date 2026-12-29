package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// npmCopilotFixture builds a fake npm global install layout under dir:
// bin/copilot -> ../lib/node_modules/@github/copilot/index.js, plus bin/npm.
func npmCopilotFixture(t *testing.T, dir string) (binPath, npmPath string) {
	t.Helper()
	target := filepath.Join(dir, "lib", "node_modules", "@github", "copilot", "index.js")
	writeTestFile(t, target, "binary", 0o755)
	npmPath = filepath.Join(dir, "bin", "npm")
	writeTestFile(t, npmPath, "binary", 0o755)
	binPath = filepath.Join(dir, "bin", "copilot")
	rel, err := filepath.Rel(filepath.Dir(binPath), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, binPath); err != nil {
		t.Fatal(err)
	}
	return binPath, npmPath
}

func TestRemovalCommandForNPMGlobal(t *testing.T) {
	dir := t.TempDir()
	binPath, npmPath := npmCopilotFixture(t, dir)
	resolved, err := filepath.EvalSymlinks(binPath)
	if err != nil {
		t.Fatal(err)
	}
	yes := func(string) bool { return true }
	// The prefix must be pinned: an npm shim derives its global prefix
	// from whichever node the environment resolves, and silently
	// uninstalls from the wrong tree (exit 0, "up to date") otherwise.
	want := npmPath + " uninstall -g --prefix " + dir + " @github/copilot"
	if got, hint := npmRemovalCommand(binPath, resolved, os.Stat, yes); got != want || hint != "" {
		t.Errorf("npmRemovalCommand(scoped) = %q, %q, want %q", got, hint, want)
	}

	// Root must never run an npm for us, so a tree that the user can't change
	// is left alone, and the user sees the command instead.
	for _, readOnly := range []string{filepath.Join(dir, "bin"), filepath.Join(dir, "lib", "node_modules")} {
		writable := func(path string) bool { return path != readOnly }
		got, hint := npmRemovalCommand(binPath, resolved, os.Stat, writable)
		if got != "" || hint != "sudo "+want {
			t.Errorf("with %s read-only: %q, %q, want only the hint", readOnly, got, hint)
		}
	}

	plain := filepath.Join(dir, "dust")
	writeTestFile(t, plain, "binary", 0o755)
	if got, hint := npmRemovalCommand(plain, plain, os.Stat, yes); got+hint != "" {
		t.Errorf("npmRemovalCommand(plain) = %q, %q, want none", got, hint)
	}
	if err := os.Remove(npmPath); err != nil {
		t.Fatal(err)
	}
	if got, hint := npmRemovalCommand(binPath, resolved, os.Stat, yes); got+hint != "" {
		t.Errorf("npmRemovalCommand without that npm = %q, %q, want none", got, hint)
	}
}

// TestShownNPMCommandIsTheOneThatRuns uses a script in place of npm that
// records how it was called.
func TestShownNPMCommandIsTheOneThatRuns(t *testing.T) {
	dir := t.TempDir()
	binPath, npmPath := npmCopilotFixture(t, dir)
	record := filepath.Join(dir, "record")
	writeTestFile(t, npmPath, "#!/bin/sh\necho \"$0 $*\" > '"+record+"'\nrm '"+binPath+"'\n", 0o755)
	shown, _ := npmRemovalCommand(binPath, resolvePathLinks(binPath), os.Stat, writable)

	removed, err := RemoveShadowedBinaries([]string{binPath})
	if err != nil || len(removed) != 1 {
		t.Fatalf("removed = %v, err = %v", removed, err)
	}
	ran, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(ran)); got != shown {
		t.Fatalf("ran %q, but showed %q", got, shown)
	}
}

func TestRemoveShadowedBinaries(t *testing.T) {
	t.Run("removes user-owned files and tolerates missing ones", func(t *testing.T) {
		dir := t.TempDir()
		one := filepath.Join(dir, "dust")
		two := filepath.Join(dir, "broot")
		writeTestFile(t, one, "binary", 0o755)
		writeTestFile(t, two, "binary", 0o755)
		missing := filepath.Join(dir, "already-gone")

		removed, err := RemoveShadowedBinaries([]string{one, missing, two})
		if err != nil {
			t.Fatal(err)
		}
		if len(removed) != 3 {
			t.Fatalf("removed = %v, want all three paths", removed)
		}
		for _, path := range []string{one, two} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s still exists (stat err = %v)", path, err)
			}
		}
	})

	t.Run("permission errors fall back to sudo", func(t *testing.T) {
		originalRemove, originalSudo := removeFile, sudoRemoveFile
		t.Cleanup(func() { removeFile, sudoRemoveFile = originalRemove, originalSudo })

		removeFile = func(string) error { return fs.ErrPermission }
		var sudoPaths []string
		sudoRemoveFile = func(path string) error {
			sudoPaths = append(sudoPaths, path)
			return nil
		}

		removed, err := RemoveShadowedBinaries([]string{"/usr/bin/dust"})
		if err != nil {
			t.Fatal(err)
		}
		if len(removed) != 1 || removed[0] != "/usr/bin/dust" {
			t.Fatalf("removed = %v, want [/usr/bin/dust]", removed)
		}
		if len(sudoPaths) != 1 || sudoPaths[0] != "/usr/bin/dust" {
			t.Fatalf("sudo calls = %v, want [/usr/bin/dust]", sudoPaths)
		}
	})

	t.Run("sudo failure is reported and excludes the path", func(t *testing.T) {
		originalRemove, originalSudo := removeFile, sudoRemoveFile
		t.Cleanup(func() { removeFile, sudoRemoveFile = originalRemove, originalSudo })

		removeFile = func(string) error { return fs.ErrPermission }
		sudoRemoveFile = func(string) error { return errors.New("sudo: a password is required") }

		removed, err := RemoveShadowedBinaries([]string{"/usr/bin/dust"})
		if err == nil {
			t.Fatal("err = nil, want sudo failure")
		}
		if len(removed) != 0 {
			t.Fatalf("removed = %v, want none", removed)
		}
	})

	t.Run("npm global installs uninstall via npm", func(t *testing.T) {
		originalNPM := runNPM
		t.Cleanup(func() { runNPM = originalNPM })

		dir := t.TempDir()
		binPath, npmPath := npmCopilotFixture(t, dir)
		var got []string
		runNPM = func(command []string) error {
			got = command
			// Simulate a real uninstall: the bin symlink disappears.
			return os.Remove(binPath)
		}

		removed, err := RemoveShadowedBinaries([]string{binPath})
		if err != nil {
			t.Fatal(err)
		}
		if len(removed) != 1 || removed[0] != binPath {
			t.Fatalf("removed = %v, want [%s]", removed, binPath)
		}
		if want := []string{npmPath, "uninstall", "-g", "--prefix", dir, "@github/copilot"}; !slices.Equal(got, want) {
			t.Fatalf("ran %q, want %q", got, want)
		}
	})

	t.Run("npm never runs through sudo", func(t *testing.T) {
		originalNPM := runNPM
		t.Cleanup(func() { runNPM = originalNPM })

		var got []string
		runNPM = func(command []string) error {
			got = command
			return nil
		}
		// A path below node_modules needs no link, so nothing is read from the
		// real /usr.
		_, _ = RemoveShadowedBinaries([]string{"/usr/lib/node_modules/outfitter-test/bin/tool"})
		want := []string{"/usr/lib/node_modules/outfitter-test/bin/npm", "uninstall", "-g", "--prefix", "/usr", "outfitter-test"}
		if !slices.Equal(got, want) {
			t.Fatalf("ran %q, want %q", got, want)
		}
	})

	t.Run("npm silent no-op leaves the file to npm", func(t *testing.T) {
		originalNPM := runNPM
		t.Cleanup(func() { runNPM = originalNPM })

		dir := t.TempDir()
		binPath, _ := npmCopilotFixture(t, dir)
		// npm exits 0 ("up to date") but the binary is still there:
		// trust the filesystem, not the exit code.
		runNPM = func([]string) error { return nil }

		removed, err := RemoveShadowedBinaries([]string{binPath})
		if err == nil || len(removed) != 0 {
			t.Fatalf("removed = %v, err = %v, want nothing removed and an error", removed, err)
		}
		if _, err := os.Lstat(binPath); err != nil {
			t.Fatalf("npm's link was deleted behind its back: %v", err)
		}
	})

	t.Run("npm failure leaves the file to npm", func(t *testing.T) {
		originalNPM := runNPM
		t.Cleanup(func() { runNPM = originalNPM })

		dir := t.TempDir()
		binPath, _ := npmCopilotFixture(t, dir)
		runNPM = func([]string) error { return errors.New("npm failed") }

		removed, err := RemoveShadowedBinaries([]string{binPath})
		if err == nil || len(removed) != 0 {
			t.Fatalf("removed = %v, err = %v, want nothing removed and an error", removed, err)
		}
		if _, err := os.Lstat(binPath); err != nil {
			t.Fatalf("npm's link was deleted behind its back: %v", err)
		}
	})

	t.Run("empty input is a no-op", func(t *testing.T) {
		removed, err := RemoveShadowedBinaries(nil)
		if err != nil || len(removed) != 0 {
			t.Fatalf("removed = %v, err = %v, want empty/nil", removed, err)
		}
	})
}
