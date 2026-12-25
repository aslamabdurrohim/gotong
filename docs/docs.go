// Package docs holds Gotong's user docs, built into the server so agents
// can answer how-to questions about Gotong itself (the gotong_help tool).
package docs

import "embed"

// Files are the docs a user reads: what Gotong does, running the server,
// and the webhook.
//
//go:embed features.md server-setup.md webhook.md
var Files embed.FS

// Names lists the files in Files, in the order to search them.
var Names = []string{"features.md", "server-setup.md", "webhook.md"}
