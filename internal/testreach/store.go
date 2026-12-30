package testreach

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Test names one top-level test: the package directory from the module's root and the test.
type Test struct{ Dir, Name string }

func (t Test) key() string { return t.Dir + " " + t.Name }

// Store remembers, for each test that passed, what it depended on and how that hashed then.
type Store struct {
	// Setup is what every result depends on beside the module's own files, such as the Go version.
	Setup string
	// IDs holds each item id once; Passed refers to them by position.
	IDs []string
	// Passed holds the last passes of each test, newest first, each on other content.
	Passed map[string][]Pass
}

// keptPasses is how many passes of a test are kept, so that switching branches or undoing a change does not run
// again what passed there.
const keptPasses = 4

// Pass is one pass of a test.
type Pass struct {
	Items   []int
	Hash    string
	Seconds float64
}

// OpenStore reads the store at path. A store that is missing, unreadable or of another setup knows no pass.
func OpenStore(path, setup string) *Store {
	s := &Store{}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, s) != nil || s.Setup != setup || s.Passed == nil {
		s = &Store{Setup: setup, Passed: map[string][]Pass{}}
	}
	return s
}

// Save writes the store to path.
func (s *Store) Save(path string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(path, data, 0o644)
	return err
}

func (s *Store) items(p Pass) []string {
	ids := make([]string, len(p.Items))
	for i, n := range p.Items {
		if n < 0 || n >= len(s.IDs) {
			return nil
		}
		ids[i] = s.IDs[n]
	}
	return ids
}

// holds reports whether what p depended on is now as it was then.
func (s *Store) holds(x *Index, p Pass) bool {
	ids := s.items(p)
	return len(ids) > 0 && x.Hash(ids) == p.Hash
}

// Changed keeps the tests with no recorded pass whose dependencies are now as they were then. The ones known to
// take longest come first, after the unknown ones, so that none is left running alone at the end.
func (s *Store) Changed(x *Index, tests []Test) []Test {
	var changed []Test
	for _, t := range tests {
		if !slices.ContainsFunc(s.Passed[t.key()], func(p Pass) bool { return s.holds(x, p) }) {
			changed = append(changed, t)
		}
	}
	s.SlowestFirst(changed)
	return changed
}

// SlowestFirst orders tests by the time their last pass took, unknown ones first.
func (s *Store) SlowestFirst(tests []Test) {
	seconds := func(t Test) float64 {
		if passes := s.Passed[t.key()]; len(passes) > 0 {
			return passes[0].Seconds
		}
		return 1e9
	}
	slices.SortStableFunc(tests, func(a, b Test) int { return cmp.Compare(seconds(b), seconds(a)) })
}

var passLine = regexp.MustCompile(`(?m)^--- PASS: (\S+) \((\d+\.\d+)s\)$`)

// Record stores the pass of each test whose run left its files in logs: <name>.log with the output, .cover with
// the cover profile and .opened with the test log, beside <base of the directory>.base, the profile of a run of
// no test. A test that did not pass, that skipped or whose dependencies cannot be told keeps no pass on this
// content, so it runs again; its passes on other content stay, for when a change is undone.
func (s *Store) Record(x *Index, logs string, tests []Test) error {
	position := map[string]int{}
	for i, id := range s.IDs {
		position[id] = i
	}
	for _, t := range tests {
		s.Passed[t.key()] = slices.DeleteFunc(s.Passed[t.key()], func(p Pass) bool { return s.holds(x, p) })
		pkg := filepath.Base(t.Dir)
		prefix := filepath.Join(logs, pkg+"."+t.Name)
		out, err := os.ReadFile(prefix + ".log")
		if err != nil {
			return err
		}
		line := passLine.FindSubmatch(out)
		if line == nil || string(line[1]) != t.Name {
			continue
		}
		ids, err := x.reachFrom(t, prefix+".cover", filepath.Join(logs, pkg+".base"), prefix+".opened")
		if errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err != nil || x.startsItself(ids) {
			continue
		}
		p := Pass{Hash: x.Hash(ids)}
		p.Seconds, _ = strconv.ParseFloat(string(line[2]), 64)
		for _, id := range ids {
			if _, ok := position[id]; !ok {
				position[id] = len(s.IDs)
				s.IDs = append(s.IDs, id)
			}
			p.Items = append(p.Items, position[id])
		}
		passes := slices.Insert(s.Passed[t.key()], 0, p)
		s.Passed[t.key()] = passes[:min(len(passes), keptPasses)]
	}
	return nil
}

func (x *Index) reachFrom(t Test, profile, base, opened string) ([]string, error) {
	var files [3]*os.File
	for i, path := range []string{profile, base, opened} {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		files[i] = f
	}
	return x.Reach(t.Dir, t.Name, files[0], files[1], files[2])
}

// startsItself reports whether a test among ids starts the test binary again: what that process runs is in no
// profile.
func (x *Index) startsItself(ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool {
		return slices.ContainsFunc(x.decls[id], func(d *decl) bool {
			text := string(d.text[d.pos.Offset(d.node.Pos()):d.pos.Offset(d.node.End())])
			return d.test && (strings.Contains(text, "os.Args") || strings.Contains(text, "os.Executable"))
		})
	})
}

// ReadTests reads "directory name" lines.
func ReadTests(lines *bufio.Scanner) ([]Test, error) {
	var tests []Test
	for lines.Scan() {
		dir, name, ok := strings.Cut(lines.Text(), " ")
		if !ok {
			return nil, fmt.Errorf("want a directory and a test, got %q", lines.Text())
		}
		tests = append(tests, Test{dir, name})
	}
	return tests, lines.Err()
}
