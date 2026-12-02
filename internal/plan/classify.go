package plan

import (
	"strings"

	"github.com/pavp/bushi/internal/manifest"
)

type State string

const (
	Create          State = "create"
	Update          State = "update"
	Unchanged       State = "unchanged"
	Missing         State = "missing"
	Modified        State = "modified"
	Foreign         State = "foreign"
	Overwrite       State = "overwrite"
	Retire          State = "retire"
	RetiredModified State = "retired-modified"
	RetiredGone     State = "retired-gone"
	// SeedSkipped: a one-time seed whose precondition failed; nothing is written or recorded.
	SeedSkipped State = "seed-skipped"
	// SeedRemoved: the user removed a seed Bushi added; it stays recorded so it is never added again.
	SeedRemoved State = "seed-removed"
)

// OutcomeOverwritten is stored when an overwrite-if predicate held, since the predicate itself is not recorded.
const OutcomeOverwritten = "overwritten"

type ForeignPolicy string

const (
	Skip ForeignPolicy = ""
	// OverwritePrevious replaces a value Bushi does not own and records the previous one for uninstall.
	OverwritePrevious ForeignPolicy = "overwrite"
	// OverwriteIf overwrites a foreign value, recording the previous one, only when Overwritable holds for it.
	OverwriteIf ForeignPolicy = "overwrite-if"
)

// Desired is one artifact the adapter rendered; Entry.Hash is the hash of Content.
type Desired struct {
	manifest.Entry
	Content   []byte
	OnForeign ForeignPolicy
	// Overwritable is evaluated at plan time on the foreign value under OverwriteIf.
	Overwritable func(foreign []byte) bool
	// SeedIf makes the artifact a one-time seed, added only when it holds for the whole target file (nil when absent).
	SeedIf func(doc []byte) bool
	// Reclaim writes the artifact again over a value changed by hand, keeping the previous value first recorded.
	Reclaim bool
}

type Observed struct {
	Present bool
	Hash    string
	Raw     []byte
	// Doc is the whole target file, read for seed preconditions.
	Doc []byte
}

type Decision struct {
	State    State
	Desired  *Desired
	Recorded *manifest.Entry
	Previous *manifest.Previous
	Outcome  string
}

func (d Decision) ID() string {
	if d.Desired != nil {
		return d.Desired.ID
	}
	return d.Recorded.ID
}

// Classify compares desired artifacts with the manifest and the disk; it decides, it never writes.
func Classify(desired []Desired, m *manifest.Manifest, observe func(manifest.Entry) Observed) []Decision {
	var out []Decision
	wanted := map[string]bool{}
	takenOver := map[string]bool{}
	for i := range desired {
		d := &desired[i]
		wanted[d.ID] = true
		obs := observe(d.Entry)
		dec := classifyOne(d, m.Recorded(d.ID, obs.Hash), m, obs)
		if dec.Outcome == OutcomeOverwritten {
			// Several artifacts can match one foreign element; only the first takes it over and records it
			// as previous, or uninstall would restore it once per artifact. The others are added beside it.
			key := d.File + "\x00" + strings.Join(d.JSONPath, "\x00") + "\x00" + string(obs.Raw)
			if takenOver[key] {
				dec = Decision{State: Create, Desired: d}
			}
			takenOver[key] = true
		}
		out = append(out, dec)
	}
	for _, known := range m.Known() {
		if wanted[known.ID] {
			continue
		}
		obs := observe(known)
		rec := m.Recorded(known.ID, obs.Hash)
		if rec == nil {
			continue
		}
		state := RetiredModified
		switch {
		case !obs.Present:
			state = RetiredGone
		case m.Owns(rec.ID, obs.Hash):
			state = Retire
		}
		out = append(out, Decision{State: state, Recorded: rec, Previous: rec.Previous})
	}
	return out
}

func classifyOne(d *Desired, rec *manifest.Entry, m *manifest.Manifest, obs Observed) Decision {
	dec := Decision{Desired: d, Recorded: rec}
	if rec != nil {
		dec.Previous = rec.Previous
	}
	switch {
	case d.SeedIf != nil && rec != nil && (rec.Outcome == manifest.OutcomeSeedRemoved || rec.Seeded && !obs.Present):
		dec.State = SeedRemoved
	case d.SeedIf != nil && !obs.Present && rec == nil && !d.SeedIf(obs.Doc):
		dec.State = SeedSkipped
	case !obs.Present && rec != nil:
		dec.State = Missing
	case !obs.Present:
		dec.State = Create
		if d.OnForeign == OverwritePrevious {
			dec.Previous = &manifest.Previous{Present: false}
		}
	case rec != nil && obs.Hash == d.Hash:
		dec.State = Unchanged
	case m.Owns(d.ID, obs.Hash), rec != nil && d.Reclaim:
		dec.State = Update
	case rec != nil:
		dec.State = Modified
	case d.OnForeign == OverwritePrevious:
		dec.State = Overwrite
		dec.Previous = &manifest.Previous{Present: true, Value: obs.Raw}
	case d.OnForeign == OverwriteIf && obs.Hash != d.Hash && d.Overwritable != nil && d.Overwritable(obs.Raw):
		dec.State = Overwrite
		dec.Outcome = OutcomeOverwritten
		dec.Previous = &manifest.Previous{Present: true, Value: obs.Raw}
	default:
		dec.State = Foreign
	}
	return dec
}
