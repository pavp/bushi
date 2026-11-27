// Package check holds runtime-neutral findings that adapters report and core consumers print.
package check

type Consumer string

const (
	Install      Consumer = "install"
	Doctor       Consumer = "doctor"
	SessionStart Consumer = "session-start"
)

type Finding struct {
	Consumers []Consumer
	Message   string
}

// For returns the findings tagged for consumer, in order.
func For(findings []Finding, consumer Consumer) []Finding {
	var out []Finding
	for _, f := range findings {
		for _, c := range f.Consumers {
			if c == consumer {
				out = append(out, f)
				break
			}
		}
	}
	return out
}
