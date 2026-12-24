package app

import (
	"sort"

	"github.com/aslamabdurrohim/gotong/core/mcphost"
)

// CatalogApp is an app with an official remote MCP server that Gotong can
// sign in to with one tap: each one lets a new app register itself with its
// sign-in server (dynamic client registration), checked on Dec 22, 2026.
// Slack, Box, GitHub and Asana's newer server need an app registered by hand,
// so they are not here.
type CatalogApp struct {
	ID    string `json:"id"` // also the MCP server's name in Gotong
	Name  string `json:"name"`
	URL   string `json:"url"`
	About string `json:"about"`
	// Kind "local": runs on the server with no sign-in (the web browser);
	// added with AddCatalogApp. "" is an app's remote server with sign-in.
	Kind string `json:"kind,omitempty"`
	// Added: a server with this name is already set up.
	Added bool `json:"added,omitempty"`
}

// Catalog is the list "Connect an app" shows: the web browser, then apps,
// most personal first.
var Catalog = []CatalogApp{
	{ID: BrowserID, Name: "Web browser", Kind: "local", About: "Agents open and read web pages (no logins)"},
	{ID: "notion", Name: "Notion", URL: "https://mcp.notion.com/mcp", About: "Notes, pages and databases"},
	{ID: "todoist", Name: "Todoist", URL: "https://ai.todoist.net/mcp", About: "To-do lists and tasks"},
	{ID: "calendly", Name: "Calendly", URL: "https://mcp.calendly.com", About: "Meeting bookings"},
	{ID: "airtable", Name: "Airtable", URL: "https://mcp.airtable.com/mcp", About: "Tables and records"},
	{ID: "canva", Name: "Canva", URL: "https://mcp.canva.com/mcp", About: "Designs"},
	{ID: "miro", Name: "Miro", URL: "https://mcp.miro.com/", About: "Whiteboards"},
	{ID: "linear", Name: "Linear", URL: "https://mcp.linear.app/mcp", About: "Issues and projects"},
	{ID: "atlassian", Name: "Jira and Confluence", URL: "https://mcp.atlassian.com/v1/mcp", About: "Atlassian issues and pages"},
	{ID: "clickup", Name: "ClickUp", URL: "https://mcp.clickup.com/mcp", About: "Tasks and docs"},
	{ID: "monday", Name: "monday.com", URL: "https://mcp.monday.com/mcp", About: "Boards and work items"},
}

// MCPCatalog lists the apps "Connect an app" offers, marking those already
// set up.
func (a *App) MCPCatalog() ([]CatalogApp, error) {
	cfg, err := mcphost.LoadConfig(a.mcpPath())
	if err != nil {
		return nil, err
	}
	out := make([]CatalogApp, len(Catalog))
	copy(out, Catalog)
	for i := range out {
		_, out[i].Added = cfg.MCPServers[out[i].ID]
	}
	return out, nil
}

// catalogIDs is used by tests: every ID is a valid server name.
func catalogIDs() []string {
	ids := make([]string, 0, len(Catalog))
	for _, c := range Catalog {
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)
	return ids
}
