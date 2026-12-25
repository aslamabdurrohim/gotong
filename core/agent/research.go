package agent

import "context"

// Deep research: one reply in which the agent searches and reads more
// than usual and writes a long report with sources. The web tools read
// this from the context to allow more searches and pages.

type researchKey struct{}

// WithResearch marks ctx as a deep-research reply.
func WithResearch(ctx context.Context) context.Context {
	return context.WithValue(ctx, researchKey{}, true)
}

// IsResearch says whether ctx is a deep-research reply.
func IsResearch(ctx context.Context) bool {
	v, _ := ctx.Value(researchKey{}).(bool)
	return v
}
