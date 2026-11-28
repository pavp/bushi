// Package check holds runtime-neutral findings that adapters report and core consumers print.
package check

type Consumer string

const (
	Install      Consumer = "install"
	Doctor       Consumer = "doctor"
	SessionStart Consumer = "session-start"
)

type Level string

const (
	OK   Level = "ok"
	Warn Level = "warn"
	Fail Level = "fail"
)

type Finding struct {
	// ID is stable across releases: doctor's --json output exposes it.
	ID        string
	Level     Level
	Consumers []Consumer
	Message   string
	Remedy    string
}

// Text is the message followed by its remedy, for consumers that print one line.
func (f Finding) Text() string {
	if f.Remedy == "" {
		return f.Message
	}
	return f.Message + "; " + f.Remedy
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
