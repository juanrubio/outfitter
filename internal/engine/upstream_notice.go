package engine

import (
	"context"
	"fmt"

	"github.com/juanrubio/outfitter/internal/domain"
)

// aptUpstreamNotice compares what apt can install with the project's latest
// release, for tools that declare an upstream repository.
func (i *Inspector) aptUpstreamNotice(
	ctx context.Context,
	tool domain.Tool,
	state domain.ToolState,
	candidate, token string,
) string {
	if tool.Backend != domain.BackendAPT || tool.UpstreamRepo == "" ||
		state.Provenance != domain.ProvenanceAPT {
		return ""
	}
	upstream, err := i.githubLatest(ctx, tool.UpstreamRepo, token)
	if err != nil {
		return fmt.Sprintf("Could not check the upstream release: %v", err)
	}
	return upstreamNotice(NormalizeVersion(candidate), NormalizeVersion(upstream), tool.UpstreamDocs)
}

// upstreamNotice returns the advice to show when upstream has moved past the
// newest version apt offers (candidate), or "" when there is nothing to say.
func upstreamNotice(candidate, upstream, docsURL string) string {
	// Any newer release counts: an old version that looks current is the
	// problem being reported, and a patch may carry a security fix.
	if candidate == "" || upstream == "" || domain.CompareVersions(upstream, candidate) <= 0 {
		return ""
	}
	notice := fmt.Sprintf("Upstream has %s but apt offers %s.", upstream, candidate)
	if docsURL != "" {
		notice += " Official install instructions: " + docsURL
	}
	return notice
}
