package engine

import (
	"strings"
	"testing"
)

func TestUpstreamNotice(t *testing.T) {
	t.Parallel()
	const docs = "https://example.test/install"
	got := upstreamNotice("2.46.0", "2.108.0", docs)
	for _, want := range []string{"2.46.0", "2.108.0", docs} {
		if !strings.Contains(got, want) {
			t.Errorf("notice %q does not mention %q", got, want)
		}
	}
	for name, versions := range map[string][2]string{
		"current":        {"2.108.0", "2.108.0"},
		"apt is ahead":   {"2.109.0", "2.108.0"},
		"unknown latest": {"2.46.0", ""},
	} {
		if got := upstreamNotice(versions[0], versions[1], docs); got != "" {
			t.Errorf("%s: unexpected notice %q", name, got)
		}
	}
}
