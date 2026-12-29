package main

import (
	"strings"
	"testing"
)

const productTables = "## 4. Built-In Opinionated Catalog\n\n" +
	"### Category 1: Coding Harnesses (`harnesses`)\n| ID | Name |\n| :--- | :--- |\n| `codex` | Codex |\n\n" +
	"### Category 2: Terminal (`terminal`)\n| ID | Name |\n| :--- | :--- |\n| `tmux` | tmux |\n| `gh` | GitHub CLI |\n\n" +
	"## 5. User Catalog\n\n| Key | Meaning |\n| :--- | :--- |\n"

func TestCheckToolRowsAcceptsCompleteTables(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/specs/product.md", productTables)
	if err := checkToolRows(root, countedCatalog()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckToolRowsRejectsMissingTools(t *testing.T) {
	const row = "| `gh` | GitHub CLI |\n"
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"no row", strings.Replace(productTables, row, "", 1), "gh"},
		{"mentioned in prose only", strings.Replace(productTables, row, "\n`gh` is a built-in tool.\n", 1), "gh"},
		{"row of a tool with a longer ID", strings.Replace(productTables, row, "| `gh-dash` | gh-dash |\n", 1), "gh"},
		{"row in another section", strings.Replace(productTables, row, "", 1) + row, "gh"},
		{"section renamed", strings.Replace(productTables, "Built-In Opinionated", "Default", 1), "Built-In Opinionated Catalog"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "docs/specs/product.md", test.content)
			err := checkToolRows(root, countedCatalog())
			if err == nil {
				t.Fatal("expected a missing row to be reported")
			}
			_, problem, _ := strings.Cut(err.Error(), "\n")
			if !strings.Contains(problem, `"`+test.want+`"`) || strings.Contains(problem, "tmux") {
				t.Fatalf("err = %v, want only %q", err, test.want)
			}
		})
	}
}
