package catalog

import (
	"regexp"
	"strings"

	"github.com/juanrubio/outfitter/internal/domain"
)

var ubiExeOption = regexp.MustCompile(`\[exe=`)

// rewriteUbi maps the backend mise 2026.12 removed onto its replacement, so
// user catalogs written with "mise:ubi" keep working.
func rewriteUbi(tool domain.Tool) domain.Tool {
	if tool.Backend != domain.BackendMiseUbi {
		return tool
	}
	replace := func(value string) string {
		return ubiExeOption.ReplaceAllString(strings.ReplaceAll(value, "ubi:", "github:"), "[bin=")
	}
	tool.Backend = domain.BackendMiseGitHub
	tool.Package = replace(strings.TrimPrefix(tool.Package, "ubi:"))
	tool.InstallCmd = replace(tool.InstallCmd)
	tool.UpdateCmd = replace(tool.UpdateCmd)
	tool.RemoveCmd = replace(tool.RemoveCmd)
	return tool
}
