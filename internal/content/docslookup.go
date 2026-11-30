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
	// MemoryMode is MemoryModeModel or MemoryModeHybrid; empty means MemoryModeModel.
	MemoryMode string
}

const (
	MemoryModeModel  = "model"
	MemoryModeHybrid = "hybrid"
)

// MemoryModes are the values bushi install --memory-mode takes.
var MemoryModes = []string{MemoryModeModel, MemoryModeHybrid}
