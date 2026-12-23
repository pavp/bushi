package content

// DocsLookup is a documentation server the agent queries before coding against an unfamiliar library API.
type DocsLookup struct {
	Name string
	URL  string
}

var context7 = DocsLookup{Name: "context7", URL: "https://mcp.context7.com/mcp"}

// DocsServer is the documentation server Bushi installs unless the user opts out.
func DocsServer() DocsLookup { return context7 }

// Features turns optional parts of the desired state off; the zero value installs everything.
type Features struct {
	NoDocsLookup bool
	NoMemory     bool
	// NoMemorySection leaves the Memory section out of the instructions while Engram stays installed.
	NoMemorySection bool
	// NoAgentDocsLookup leaves the documentation server out of the agents' definitions, on a runtime whose agents
	// cannot reach it.
	NoAgentDocsLookup bool
	// Vocabulary is the runtime's wording for its tools and product.
	Vocabulary Vocabulary
}
