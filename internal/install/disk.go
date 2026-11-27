package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

func readOptional(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

func observe(e manifest.Entry) (plan.Observed, error) {
	data, err := readOptional(e.File)
	if err != nil || data == nil {
		return plan.Observed{}, err
	}
	switch e.Kind {
	case manifest.KindFile:
		return plan.Observed{Present: true, Hash: manifest.HashBytes(data), Raw: data}, nil
	case manifest.KindJSON:
		raw, ok, err := jsonedit.Get(data, e.JSONPath)
		if err != nil || !ok {
			return plan.Observed{Doc: data}, wrap(e.File, err)
		}
		return observedJSON(raw, data)
	default:
		_, raw, ok, err := findElement(data, e.JSONPath, e.Match)
		if err != nil || !ok {
			return plan.Observed{Doc: data}, wrap(e.File, err)
		}
		return observedJSON(raw, data)
	}
}

func observedJSON(raw, doc []byte) (plan.Observed, error) {
	hash, err := manifest.HashJSON(raw)
	return plan.Observed{Present: true, Hash: hash, Raw: raw, Doc: doc}, err
}

func wrap(file string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", file, err)
}

// findElement locates the array element holding match as one of its string values.
func findElement(doc []byte, path []string, match string) (int, []byte, bool, error) {
	return findElementWhere(doc, path, func(s string) bool { return s == match })
}

func findElementWhere(doc []byte, path []string, pred func(string) bool) (int, []byte, bool, error) {
	raw, ok, err := jsonedit.Get(doc, path)
	if err != nil || !ok {
		return 0, nil, false, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return 0, nil, false, nil
	}
	for i, item := range items {
		var v any
		json.Unmarshal(item, &v)
		if containsString(v, pred) {
			return i, item, true, nil
		}
	}
	return 0, nil, false, nil
}

func containsString(v any, pred func(string) bool) bool {
	switch x := v.(type) {
	case string:
		return pred(x)
	case []any:
		for _, e := range x {
			if containsString(e, pred) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if containsString(e, pred) {
				return true
			}
		}
	}
	return false
}

// jsonChange is evaluated against the document as it stands when its turn comes,
// because earlier edits shift array positions.
type jsonChange struct {
	file string
	ops  func(doc []byte) ([]jsonedit.Op, error)
}

func setChange(e manifest.Entry, value []byte) jsonChange {
	return jsonChange{e.File, func([]byte) ([]jsonedit.Op, error) { return []jsonedit.Op{jsonedit.SetOp(e.JSONPath, value)}, nil }}
}

func elementChange(e manifest.Entry, value []byte) jsonChange {
	return jsonChange{e.File, func(doc []byte) ([]jsonedit.Op, error) {
		var ops []jsonedit.Op
		i, _, found, err := findElement(doc, e.JSONPath, e.Match)
		if err != nil {
			return nil, err
		}
		if found {
			ops = append(ops, jsonedit.DeleteAtOp(e.JSONPath, i))
		}
		if value != nil {
			ops = append(ops, jsonedit.AppendOp(e.JSONPath, value))
		}
		return ops, nil
	}}
}

func deleteChange(e manifest.Entry) jsonChange {
	return jsonChange{e.File, func([]byte) ([]jsonedit.Op, error) { return []jsonedit.Op{jsonedit.DeleteOp(e.JSONPath)}, nil }}
}

// applyJSON edits each file once; it retries when another writer (Claude Code) changed the file meanwhile.
func applyJSON(changes []jsonChange) error {
	var files []string
	byFile := map[string][]jsonChange{}
	for _, c := range changes {
		if _, ok := byFile[c.file]; !ok {
			files = append(files, c.file)
		}
		byFile[c.file] = append(byFile[c.file], c)
	}
	for _, f := range files {
		if err := applyFile(f, byFile[f]); err != nil {
			return wrap(f, err)
		}
	}
	return nil
}

// beforeCompare lets tests act as a concurrent writer between the edit and the re-read.
var beforeCompare = func(string) {}

func applyFile(path string, changes []jsonChange) error {
	for attempt := 0; attempt < 3; attempt++ {
		original, err := readOptional(path)
		if err != nil {
			return err
		}
		doc := original
		for _, c := range changes {
			ops, err := c.ops(doc)
			if err != nil {
				return err
			}
			if doc, err = jsonedit.Apply(doc, ops); err != nil {
				return err
			}
		}
		beforeCompare(path)
		current, err := readOptional(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, original) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		// Shared JSON can hold credentials (.claude.json does), so a file Bushi creates is private.
		_, err = atomicfile.Write(path, doc, 0o600)
		return err
	}
	return errors.New("file kept changing during the edit; run again")
}

func writeOwnedFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_, err := atomicfile.Write(path, content, 0o644)
	return err
}
