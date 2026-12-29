package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/juanrubio/outfitter/internal/catalog"
)

const (
	productSpec    = "docs/specs/product.md"
	catalogHeading = "Built-In Opinionated Catalog"
)

var catalogSection = regexp.MustCompile(`(?ms)^## [\d.]+ ` + catalogHeading + `$.*?(?:^## |\z)`)

// checkToolRows requires a table row for every tool of cat in the catalog
// section of the product specification.
func checkToolRows(root string, cat *catalog.Catalog) error {
	data, err := os.ReadFile(filepath.Join(root, productSpec))
	if err != nil {
		return fmt.Errorf("check catalog tables: %w", err)
	}
	section := catalogSection.FindString(stripFences(string(data)))
	if section == "" {
		return fmt.Errorf("docs-check failed on catalog tables:\n%s: no section is titled %q", productSpec, catalogHeading)
	}
	var failures []string
	for _, tool := range cat.Tools {
		if !strings.Contains(section, "\n| `"+tool.ID+"` |") {
			failures = append(failures, fmt.Sprintf("%s: no table row for tool %q", productSpec, tool.ID))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("docs-check failed on catalog tables:\n%s", strings.Join(failures, "\n"))
	}
	return nil
}
