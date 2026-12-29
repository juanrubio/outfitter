package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/juanrubio/outfitter/internal/domain"
)

func shadowModel(t *testing.T, onRemove func([]string) ([]string, error)) *Model {
	return shadowModelSized(t, onRemove, 120, 40)
}

func shadowModelSized(t *testing.T, onRemove func([]string) ([]string, error), width, height int) *Model {
	t.Helper()
	m, err := NewModel(Options{
		Demo: true, Width: width, Height: height,
		OnRemoveShadows: onRemove,
	})
	if err != nil {
		t.Fatal(err)
	}
	for id, shadow := range map[string]string{
		"tmux": "/home/test/old/tmux",
		"dust": "/home/test/old/dust",
	} {
		state := m.states[id]
		state.ShadowedBy = shadow
		state.ShadowVersion = "0.0.1"
		state.ShadowOwner = domain.OwnerStandalone
		m.states[id] = state
	}
	return m
}

func TestShadowModalListsBinariesAndSelectiveRemoval(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	var swept []string
	m := shadowModel(t, func(paths []string) ([]string, error) {
		swept = append([]string(nil), paths...)
		return paths, nil
	})

	pressKey(m, 'S', "S")
	if m.view != "shadows" {
		t.Fatalf("view after S = %q, want shadows", m.view)
	}
	screen := m.View().Content
	assertScreen(t, screen, 120, 40)
	for _, want := range []string{"SHADOWED BINARIES", "tmux", "/home/test/old/tmux", "dust", "/home/test/old/dust", "[x]", "Space", "Enter"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("shadow modal missing %q:\n%s", want, screen)
		}
	}

	// Catalog order puts tmux first; move to dust and uncheck it.
	pressKey(m, 'j', "j")
	pressKey(m, ' ', " ")
	if !strings.Contains(m.View().Content, "[ ]") {
		t.Fatalf("unchecked row not rendered:\n%s", m.View().Content)
	}

	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(swept) != 1 || swept[0] != "/home/test/old/tmux" {
		t.Fatalf("swept = %v, want only tmux", swept)
	}
	if m.states["tmux"].ShadowedBy != "" {
		t.Fatal("removed tmux shadow should clear")
	}
	if m.states["dust"].ShadowedBy != "/home/test/old/dust" {
		t.Fatalf("unchecked dust shadow changed: %q", m.states["dust"].ShadowedBy)
	}
	if m.view != "catalog" || !strings.Contains(m.View().Content, "⚠ 1 shadowed") {
		t.Fatalf("after selective sweep view=%q screen:\n%s", m.view, m.View().Content)
	}
}

func TestShadowModalCompactLayout(t *testing.T) {
	m := shadowModelSized(t, nil, 80, 24)
	pressKey(m, 'S', "S")
	screen := m.View().Content
	assertScreen(t, screen, 80, 24)
	if !strings.Contains(screen, "/home/test/old/tmux") || !strings.Contains(screen, "Enter Remove") {
		t.Fatalf("compact shadow modal missing path or action:\n%s", screen)
	}
}

func TestShadowModalCancelAndNoneSelected(t *testing.T) {
	called := false
	m := shadowModel(t, func(paths []string) ([]string, error) {
		called = true
		return paths, nil
	})

	pressKey(m, 'S', "S")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.view != "catalog" || called {
		t.Fatalf("after Esc view=%q called=%v", m.view, called)
	}

	// Reopening starts from all checked; unchecking both makes Enter a no-op.
	pressKey(m, 'S', "S")
	pressKey(m, ' ', " ")
	pressKey(m, 'j', "j")
	pressKey(m, ' ', " ")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if called {
		t.Fatal("sweep ran with nothing selected")
	}
	if m.view != "shadows" || !strings.Contains(m.notice, "Select at least one") {
		t.Fatalf("none-selected view=%q notice=%q", m.view, m.notice)
	}
}

// nvmNode is as long as a real path, so truncation shows up in the tests.
const nvmNode = "/home/someone/.nvm/versions/node/v26.14.0/bin/node"

// ownedShadowModel adds a Node that belongs to nvm to the two removable
// shadows of shadowModel.
func ownedShadowModel(t *testing.T, onRemove func([]string) ([]string, error)) *Model {
	t.Helper()
	m := shadowModel(t, onRemove)
	state := m.states["node"]
	state.ShadowedBy = nvmNode
	state.ShadowVersion = "20.1.0"
	state.ShadowOwner = domain.OwnerNVM
	m.states["node"] = state
	return m
}

func TestShadowModalNeverRemovesOwnedCopies(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	var swept []string
	m := ownedShadowModel(t, func(paths []string) ([]string, error) {
		swept = append(swept, paths...)
		return paths, nil
	})
	if !strings.Contains(m.View().Content, "⚠ 3 shadowed") {
		t.Fatalf("owned shadow missing from the count:\n%s", m.View().Content)
	}

	pressKey(m, 'S', "S")
	screen := m.View().Content
	for _, want := range []string{nvmNode, "owned by nvm, so Outfitter won't remove it", "2 of 2 selected"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("shadow modal missing %q:\n%s", want, screen)
		}
	}

	// Neither toggling the row nor select-all may put it in the sweep.
	pressKey(m, 'k', "k")
	pressKey(m, ' ', " ")
	if !strings.Contains(m.notice, "owned by nvm") {
		t.Fatalf("notice after toggling an owned copy = %q", m.notice)
	}
	pressKey(m, 'a', "a")
	pressKey(m, 'a', "a")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(swept) != 2 {
		t.Fatalf("swept = %v, want only the two unowned copies", swept)
	}
	for _, path := range swept {
		if strings.Contains(path, ".nvm") {
			t.Fatalf("swept nvm's Node: %v", swept)
		}
	}
	if m.states["node"].ShadowedBy == "" {
		t.Fatal("owned shadow is no longer reported after the sweep")
	}
}

func TestShadowModalWithOnlyOwnedCopies(t *testing.T) {
	called := false
	m := ownedShadowModel(t, func(paths []string) ([]string, error) {
		called = true
		return paths, nil
	})
	for _, id := range []string{"tmux", "dust"} {
		state := m.states[id]
		state.ShadowedBy = ""
		m.states[id] = state
	}
	pressKey(m, 'S', "S")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if called {
		t.Fatal("sweep ran although every copy is owned")
	}
	if m.view != "shadows" || !strings.Contains(m.notice, "Nothing to remove") {
		t.Fatalf("view=%q notice=%q", m.view, m.notice)
	}
}

func TestInspectorWarnsAboutOwnedShadowWithoutRemoval(t *testing.T) {
	m := ownedShadowModel(t, nil)
	pressKey(m, '5', "5")
	screen := m.View().Content
	for _, want := range []string{"Shadowed by /home/someone/.nvm/", "owned by nvm"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("inspector missing %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "rm /home/someone/.nvm") {
		t.Fatalf("inspector offers to delete nvm's Node:\n%s", screen)
	}
}

func TestOwnedShadowNamesItsOwnerOnASmallScreen(t *testing.T) {
	m := shadowModelSized(t, nil, 80, 24)
	state := m.states["node"]
	state.ShadowedBy, state.ShadowVersion, state.ShadowOwner = nvmNode, "26.14.0", domain.OwnerUnknown
	m.states["node"] = state
	pressKey(m, 'S', "S")
	pressKey(m, 'k', "k")
	screen := m.View().Content
	assertScreen(t, screen, 80, 24)
	if !strings.Contains(screen, "owned by another manager") {
		t.Fatalf("owner cut off at 80 columns:\n%s", screen)
	}
}

// TestShadowSweepRechecksOwnership covers a copy that another manager took
// over after the last inspection, for example from a cached state.
func TestShadowSweepRechecksOwnership(t *testing.T) {
	var swept []string
	m := shadowModel(t, func(paths []string) ([]string, error) {
		swept = append(swept, paths...)
		return paths, nil
	})
	state := m.states["omp"]
	state.ShadowedBy, state.ShadowVersion, state.ShadowOwner = "/home/test/.local/bin/omp", "19.0.0", domain.OwnerStandalone
	m.states["omp"] = state
	m.shadowOwner = func(tool domain.Tool, _ string) domain.Owner {
		if tool.ID == "omp" {
			return domain.OwnerNPM
		}
		return domain.OwnerStandalone
	}

	pressKey(m, 'S', "S")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(swept) != 2 {
		t.Fatalf("swept = %v, want only the two unowned copies", swept)
	}
	if got := m.states["omp"]; got.ShadowedBy == "" || got.ShadowOwner != "npm" {
		t.Fatalf("omp state = %+v, want the shadow kept and owned by npm", got)
	}
}

// TestShadowSweepAcceptsACopyThatIsGone covers a copy that the user deleted by
// hand after the last inspection: its warning clears like any removed copy's.
func TestShadowSweepAcceptsACopyThatIsGone(t *testing.T) {
	m := shadowModel(t, func(paths []string) ([]string, error) { return paths, nil })
	state := m.states["omp"]
	state.ShadowedBy, state.ShadowVersion, state.ShadowOwner = "/home/test/.local/bin/omp", "19.0.0", domain.OwnerStandalone
	m.states["omp"] = state
	m.shadowOwner = func(tool domain.Tool, _ string) domain.Owner {
		if tool.ID == "omp" {
			return ""
		}
		return domain.OwnerStandalone
	}

	pressKey(m, 'S', "S")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.states["omp"]; got.ShadowedBy != "" {
		t.Fatalf("omp still reports a shadow that is gone: %+v", got)
	}
}
