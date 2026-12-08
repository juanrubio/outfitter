package tui

import (
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/catalog"
	"github.com/juanrubio/outfitter/internal/domain"
)

func runtimeModel(t *testing.T, states map[string]domain.ToolState) *Model {
	t.Helper()
	cat, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	m := modelForCatalog(t, cat)
	m.states = states
	return m
}

func TestRuntimeWarningListsOutdatedMiseRuntimes(t *testing.T) {
	m := runtimeModel(t, map[string]domain.ToolState{
		"node": {InstalledVersion: "24.22.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceMise},
		"uv":   {InstalledVersion: "0.13.7", LatestVersion: "0.13.13", Provenance: domain.ProvenanceMise},
	})
	got := m.runtimeWarning()
	for _, want := range []string{"Node.js 24.22.0 → 24.23.0", "uv 0.13.7 → 0.13.13", "[u] queue updates"} {
		if !strings.Contains(got, want) {
			t.Errorf("runtimeWarning() = %q, missing %q", got, want)
		}
	}
	if view := m.View().Content; !strings.Contains(view, "Node.js 24.22.0 → 24.23.0") {
		t.Error("header does not render the runtime warning")
	}
}

func TestRuntimeWarningEmptyWhenCurrentOrUnmanaged(t *testing.T) {
	tests := []struct {
		name   string
		states map[string]domain.ToolState
	}{
		{"up to date", map[string]domain.ToolState{
			"node": {InstalledVersion: "24.23.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceMise},
		}},
		{"external nvm node", map[string]domain.ToolState{
			"node": {InstalledVersion: "20.1.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceExternal},
		}},
		{"latest unknown", map[string]domain.ToolState{
			"node": {InstalledVersion: "24.22.0", Provenance: domain.ProvenanceMise, CheckStatus: domain.StatusError},
		}},
		{"nothing known", map[string]domain.ToolState{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := runtimeModel(t, test.states)
			if got := m.runtimeWarning(); got != "" {
				t.Fatalf("runtimeWarning() = %q, want empty", got)
			}
		})
	}
}

func TestUQueuesOutdatedRuntimes(t *testing.T) {
	m := runtimeModel(t, map[string]domain.ToolState{
		"node": {InstalledVersion: "24.22.0", LatestVersion: "24.23.0", Provenance: domain.ProvenanceMise},
		"uv":   {InstalledVersion: "0.13.13", LatestVersion: "0.13.13", Provenance: domain.ProvenanceMise},
	})
	pressKey(m, 'u', "u")
	if m.actions["node"] != domain.ActionUpdate {
		t.Fatalf("node action = %q, want update", m.actions["node"])
	}
	if _, queued := m.actions["uv"]; queued {
		t.Fatal("up-to-date uv was queued")
	}
}

func TestJumpToRuntimesCategory(t *testing.T) {
	m, err := NewModel(Options{Demo: true, Width: 120, Height: 40})
	if err != nil {
		t.Fatal(err)
	}
	pressKey(m, '5', "5")
	if m.selected != "node" {
		t.Fatalf("5 selected %q, want node", m.selected)
	}
}

func TestDemoShowsOutdatedRuntime(t *testing.T) {
	m, err := NewModel(Options{Demo: true, Width: 160, Height: 40})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.runtimeWarning(); !strings.Contains(got, "Node.js 24.22.0 → 24.23.0") {
		t.Fatalf("demo runtimeWarning() = %q, want the fictional outdated Node", got)
	}
	if !strings.Contains(m.View().Content, "[u] queue updates") {
		t.Fatal("demo header does not render the runtime warning")
	}
}
