package content

// DocsLookup is a documentation server the agent queries before coding against an unfamiliar library API.
type DocsLookup struct {
	Name string
	URL  string
}

var context7 = DocsLookup{Name: "context7", URL: "https://mcp.context7.com/mcp"}

// Features turns optional parts of the desired state off; the zero value installs everything.
type Features struct {
	NoDocsLookup bool
}
