package main

import (
	"strings"
	"testing"

	"github.com/juanrubio/outfitter/internal/catalog"
	"github.com/juanrubio/outfitter/internal/domain"
)

const (
	readmeCounts  = "Ships with **3 curated tools** across 2 categories and 2 profiles (`desktop`, `minimal`).\n"
	productCounts = "Outfitter ships with 3 curated tools across 2 categories and 2 preset profiles.\n"
	tuiCounts     = "1. **Full Desktop (`desktop`) includes 3 tools** across everything.\n" +
		"2. **Minimal Core (`minimal`) — 1 tools:** `tmux`.\n"
)

func countedCatalog() *catalog.Catalog {
	return &catalog.Catalog{
		Tools:      []domain.Tool{{ID: "codex"}, {ID: "tmux"}, {ID: "gh"}},
		Categories: []domain.Category{{ID: "harnesses"}, {ID: "terminal"}},
		Profiles: []domain.Profile{
			{ID: "desktop", Tools: []string{"codex", "tmux", "gh"}},
			{ID: "minimal", Tools: []string{"tmux"}},
		},
	}
}

func writeCountedDocs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "README.md", readmeCounts)
	write(t, root, "docs/specs/product.md", productCounts)
	write(t, root, "docs/specs/tui.md", tuiCounts)
	return root
}

func TestCheckCountsAcceptsMatchingDocs(t *testing.T) {
	if err := checkCounts(writeCountedDocs(t), countedCatalog()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckCountsRejectsStaleDocs(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		content string
		want    string
	}{
		{
			"total in the README", "README.md",
			strings.Replace(readmeCounts, "3 curated", "2 curated", 1),
			"README.md: says 2 tools, the embedded catalog has 3",
		},
		{
			"total in the product spec", "docs/specs/product.md",
			strings.Replace(productCounts, "3 curated", "13 curated", 1),
			"docs/specs/product.md: says 13 tools, the embedded catalog has 3",
		},
		{
			"categories", "README.md",
			strings.Replace(readmeCounts, "2 categories", "4 categories", 1),
			"README.md: says 4 categories, the embedded catalog has 2",
		},
		{
			"profiles", "docs/specs/product.md",
			strings.Replace(productCounts, "2 preset", "5 preset", 1),
			"docs/specs/product.md: says 5 profiles, the embedded catalog has 2",
		},
		{
			"tools in one profile", "docs/specs/tui.md",
			strings.Replace(tuiCounts, "— 1 tools", "— 2 tools", 1),
			"docs/specs/tui.md: says 2 tools in the minimal profile, the embedded catalog has 1",
		},
		{
			"second statement of the total", "README.md",
			readmeCounts + "\n" + strings.Replace(readmeCounts, "3 curated", "2 curated", 1),
			"README.md: says 2 tools, the embedded catalog has 3",
		},
		{
			"reworded sentence", "README.md",
			strings.Replace(readmeCounts, "across", "in", 1),
			"README.md: no sentence states the number of tools, categories, profiles",
		},
		{
			"sentence only in a code fence", "docs/specs/product.md",
			"```\n" + productCounts + "```\n",
			"docs/specs/product.md: no sentence states the number of tools, categories, profiles",
		},
		{
			"profile without a number", "docs/specs/tui.md",
			strings.Replace(tuiCounts, "includes 3 tools", "includes everything", 1),
			"docs/specs/tui.md: no sentence states the number of tools in the desktop profile",
		},
		{
			"count that no rule covers", "README.md",
			readmeCounts + "\nAll 3 built-in tools work offline.\n",
			`README.md: "3 built-in tools" is not checked`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := writeCountedDocs(t)
			write(t, root, test.file, test.content)
			err := checkCounts(root, countedCatalog())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestCheckRunsEveryCheck(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/README.md", "[Missing](missing.md)\n")
	err := check(root)
	if err == nil {
		t.Fatal("expected the broken link and the missing documents to be reported")
	}
	for _, want := range []string{"missing.md", "README.md: no such file", "product.md: no such file"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}
