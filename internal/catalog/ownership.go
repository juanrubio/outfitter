package catalog

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"github.com/juanrubio/outfitter/internal/domain"
)

// inheritOwnershipFields fills in global_only and vendor_path for a tool that
// installs the same program as a built-in one. Catalogs exported before these
// keys existed don't have them, and the tool must not lose its protection.
func inheritOwnershipFields(tool *domain.Tool, raw userTool) {
	for _, builtin := range builtinOwnership() {
		if tool.Binary != builtin.Binary || tool.Backend != builtin.Backend {
			continue
		}
		if raw.VendorPath == nil {
			tool.VendorPath = builtin.VendorPath
		}
		if raw.GlobalOnly == nil && barePackage(tool.Package) == barePackage(builtin.Package) {
			tool.GlobalOnly = builtin.GlobalOnly
		}
	}
}

// builtinOwnership returns the embedded tools that set an ownership field.
var builtinOwnership = sync.OnceValue(func() []domain.Tool {
	var embedded struct {
		Tools []domain.Tool `toml:"tools"`
	}
	// LoadDefault reports a broken embedded catalog.
	if err := toml.Unmarshal([]byte(defaultCatalogTOML), &embedded); err != nil {
		return nil
	}
	var tools []domain.Tool
	for _, tool := range embedded.Tools {
		if tool.GlobalOnly || tool.VendorPath != "" {
			tools = append(tools, tool)
		}
	}
	return tools
})

func barePackage(pkg string) string {
	pkg, _, _ = strings.Cut(strings.TrimPrefix(pkg, "github:"), "[")
	return strings.ToLower(pkg)
}

func validateVendorPaths(cat *Catalog) error {
	for _, tool := range cat.Tools {
		if path := tool.VendorPath; path != "" && !strings.HasPrefix(path, "~/") && !filepath.IsAbs(path) {
			return fmt.Errorf("tool %q: vendor_path %q must start with / or ~/", tool.ID, path)
		}
	}
	return nil
}
