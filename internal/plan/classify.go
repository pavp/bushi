package plan

import "github.com/pavp/bushi/internal/manifest"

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
)

type ForeignPolicy string

const (
	Skip ForeignPolicy = ""
	// OverwritePrevious replaces a value Bushi does not own and records the previous one for uninstall.
	OverwritePrevious ForeignPolicy = "overwrite"
)

// Desired is one artifact the adapter rendered; Entry.Hash is the hash of Content.
type Desired struct {
	manifest.Entry
	Content   []byte
	OnForeign ForeignPolicy
}

type Observed struct {
	Present bool
	Hash    string
	Raw     []byte
}

type Decision struct {
	State    State
	Desired  *Desired
	Recorded *manifest.Entry
	Previous *manifest.Previous
}

func (d Decision) ID() string {
	if d.Desired != nil {
		return d.Desired.ID
	}
	return d.Recorded.ID
}

// Classify compares desired artifacts with the manifest and the disk; it decides, it never writes.
func Classify(desired []Desired, m *manifest.Manifest, observe func(manifest.Entry) Observed) []Decision {
	recorded := map[string]*manifest.Entry{}
	for i := range m.Artifacts {
		recorded[m.Artifacts[i].ID] = &m.Artifacts[i]
	}
	var out []Decision
	wanted := map[string]bool{}
	for i := range desired {
		d := &desired[i]
		wanted[d.ID] = true
		out = append(out, classifyOne(d, recorded[d.ID], m, observe(d.Entry)))
	}
	for i := range m.Artifacts {
		rec := &m.Artifacts[i]
		if wanted[rec.ID] {
			continue
		}
		obs := observe(*rec)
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
	case !obs.Present && rec != nil:
		dec.State = Missing
	case !obs.Present:
		dec.State = Create
		if d.OnForeign == OverwritePrevious {
			dec.Previous = &manifest.Previous{Present: false}
		}
	case rec != nil && obs.Hash == d.Hash:
		dec.State = Unchanged
	case m.Owns(d.ID, obs.Hash):
		dec.State = Update
	case rec != nil:
		dec.State = Modified
	case d.OnForeign == OverwritePrevious:
		dec.State = Overwrite
		dec.Previous = &manifest.Previous{Present: true, Value: obs.Raw}
	default:
		dec.State = Foreign
	}
	return dec
}
