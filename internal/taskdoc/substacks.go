package taskdoc

import "fmt"

// Substack is a range of slices that land together.
type Substack struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

func (s Substack) String() string { return fmt.Sprintf("%d-%d", s.First, s.Last) }

// Substacks returns the slice ranges the substacks cuts split the slices into; ok is false when
// substacks is unanswered, none or invalid.
func Substacks(src []byte) (subs []Substack, ok bool) {
	n := len(SliceTasks(src))
	cuts, ok := SubstackCuts(FrontmatterValue(src, "substacks"), n)
	if !ok {
		return nil, false
	}
	first := 1
	for _, cut := range append(cuts, n) {
		subs = append(subs, Substack{first, cut})
		first = cut + 1
	}
	return subs, true
}

// ReadySubstack returns, when the task publishes by substack, the last substack whose tasks, and
// every earlier one's, are done. A task no slices row lists is built last, so while one is not done
// the last substack is not ready.
func ReadySubstack(src []byte) (ready Substack, ok bool) {
	subs, cut := Substacks(src)
	if !cut || Publish(src) != "substack" {
		return Substack{}, false
	}
	done := map[string]bool{}
	for _, t := range Tasks(src) {
		done[t.ID] = t.Done
	}
	rows := SliceTasks(src)
	listed := map[string]bool{}
	for _, ids := range rows {
		for _, id := range ids {
			listed[id] = true
		}
	}
	for _, s := range subs {
		if s.Last == len(rows) {
			for id, d := range done {
				if !d && !listed[id] {
					return ready, ok
				}
			}
		}
		for _, ids := range rows[s.First-1 : s.Last] {
			for _, id := range ids {
				if !done[id] {
					return ready, ok
				}
			}
		}
		ready, ok = s, true
	}
	return ready, ok
}
