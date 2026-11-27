// Package jsonedit edits JSON documents in place: every byte outside the edited
// member stays as it was, because Claude Code and users also write these files.
package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var ErrMalformed = errors.New("malformed JSON")

type member struct {
	key                            string
	keyStart, valueStart, valueEnd int
}

type span struct{ start, end int }

// Get returns the raw bytes of the value at path.
func Get(doc []byte, path []string) ([]byte, bool, error) {
	if err := validate(doc); err != nil {
		return nil, false, err
	}
	if isBlank(doc) {
		return nil, false, nil
	}
	s, ok, err := find(doc, path)
	if err != nil || !ok {
		return nil, false, err
	}
	return doc[s.start:s.end], true, nil
}

// Set writes value (raw JSON) at path, creating missing objects on the way.
func Set(doc []byte, path []string, value []byte) ([]byte, error) {
	if len(path) == 0 {
		return nil, errors.New("jsonedit: empty path")
	}
	if err := validate(doc); err != nil {
		return nil, err
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("jsonedit: value: %w", ErrMalformed)
	}
	if isBlank(doc) {
		doc = []byte("{}\n")
	}
	obj := skipWS(doc, 0)
	for i, key := range path {
		if doc[obj] != '{' {
			return nil, fmt.Errorf("jsonedit: %s is not an object", strings.Join(path[:i], "."))
		}
		m, found := lookup(doc, obj, key)
		if !found {
			return insertMember(doc, obj, key, nest(path[i+1:], value)), nil
		}
		if i == len(path)-1 {
			return splice(doc, m.valueStart, m.valueEnd, string(format(value, lineIndent(doc, m.keyStart), unit(doc), multiline(doc, obj)))), nil
		}
		obj = m.valueStart
	}
	return doc, nil
}

// Delete removes the member at path and reports whether it existed.
func Delete(doc []byte, path []string) ([]byte, bool, error) {
	if err := validate(doc); err != nil {
		return nil, false, err
	}
	if isBlank(doc) || len(path) == 0 {
		return doc, false, nil
	}
	parent, ok, err := find(doc, path[:len(path)-1])
	if err != nil || !ok || doc[parent.start] != '{' {
		return doc, false, err
	}
	ms := members(doc, parent.start)
	for i, m := range ms {
		if m.key == path[len(path)-1] {
			spans := make([]span, len(ms))
			for j, x := range ms {
				spans[j] = span{x.keyStart, x.valueEnd}
			}
			return removeItem(doc, parent, spans, i), true, nil
		}
	}
	return doc, false, nil
}

// Append adds value (raw JSON) to the array at path, creating the array when missing.
func Append(doc []byte, path []string, value []byte) ([]byte, error) {
	if err := validate(doc); err != nil {
		return nil, err
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("jsonedit: value: %w", ErrMalformed)
	}
	if !isBlank(doc) {
		s, ok, err := find(doc, path)
		if err != nil {
			return nil, err
		}
		if ok {
			if doc[s.start] != '[' {
				return nil, fmt.Errorf("jsonedit: %s is not an array", strings.Join(path, "."))
			}
			return insertElement(doc, s.start, value), nil
		}
	}
	var compact bytes.Buffer
	json.Compact(&compact, value)
	return Set(doc, path, []byte("["+compact.String()+"]"))
}

// DeleteAt removes the element at index from the array at path.
func DeleteAt(doc []byte, path []string, index int) ([]byte, error) {
	if err := validate(doc); err != nil {
		return nil, err
	}
	s, ok, err := find(doc, path)
	if err != nil {
		return nil, err
	}
	if !ok || doc[s.start] != '[' {
		return nil, fmt.Errorf("jsonedit: %s is not an array", strings.Join(path, "."))
	}
	els := elements(doc, s.start)
	if index < 0 || index >= len(els) {
		return nil, fmt.Errorf("jsonedit: index %d out of range for %s", index, strings.Join(path, "."))
	}
	return removeItem(doc, s, els, index), nil
}

func validate(doc []byte) error {
	if isBlank(doc) || json.Valid(doc) {
		return nil
	}
	return ErrMalformed
}

func isBlank(doc []byte) bool { return len(bytes.TrimSpace(doc)) == 0 }

func find(doc []byte, path []string) (span, bool, error) {
	start := skipWS(doc, 0)
	for i, key := range path {
		if doc[start] != '{' {
			return span{}, false, fmt.Errorf("jsonedit: %s is not an object", strings.Join(path[:i], "."))
		}
		m, ok := lookup(doc, start, key)
		if !ok {
			return span{}, false, nil
		}
		start = m.valueStart
	}
	return span{start, scanValue(doc, start)}, true, nil
}

func lookup(doc []byte, obj int, key string) (member, bool) {
	for _, m := range members(doc, obj) {
		if m.key == key {
			return m, true
		}
	}
	return member{}, false
}

func members(doc []byte, obj int) []member {
	var out []member
	i := skipWS(doc, obj+1)
	for doc[i] != '}' {
		keyEnd := scanValue(doc, i)
		var key string
		json.Unmarshal(doc[i:keyEnd], &key)
		vs := skipWS(doc, skipWS(doc, keyEnd)+1)
		ve := scanValue(doc, vs)
		out = append(out, member{key, i, vs, ve})
		i = skipWS(doc, ve)
		if doc[i] == ',' {
			i = skipWS(doc, i+1)
		}
	}
	return out
}

func elements(doc []byte, arr int) []span {
	var out []span
	i := skipWS(doc, arr+1)
	for doc[i] != ']' {
		e := scanValue(doc, i)
		out = append(out, span{i, e})
		i = skipWS(doc, e)
		if doc[i] == ',' {
			i = skipWS(doc, i+1)
		}
	}
	return out
}

func insertMember(doc []byte, obj int, key string, value []byte) []byte {
	k, _ := json.Marshal(key)
	colon := ": "
	if ms := members(doc, obj); len(ms) > 0 {
		colon = string(doc[scanValue(doc, ms[0].keyStart):ms[0].valueStart])
	}
	return insert(doc, obj, spansOf(members(doc, obj)), func(indent string, multi bool) string {
		return string(k) + colon + string(format(value, indent, unit(doc), multi))
	})
}

func insertElement(doc []byte, arr int, value []byte) []byte {
	return insert(doc, arr, elements(doc, arr), func(indent string, multi bool) string {
		return string(format(value, indent, unit(doc), multi))
	})
}

func insert(doc []byte, container int, items []span, item func(indent string, multi bool) string) []byte {
	end := scanValue(doc, container) - 1
	if len(items) == 0 {
		outer := lineIndent(doc, container)
		inner := outer + unit(doc)
		return splice(doc, container+1, end, "\n"+inner+item(inner, true)+"\n"+outer)
	}
	sep := string(doc[container+1 : items[0].start])
	multi := strings.Contains(sep, "\n")
	indent := sep[strings.LastIndex(sep, "\n")+1:]
	last := items[len(items)-1].end
	return splice(doc, last, last, ","+sep+item(indent, multi))
}

func removeItem(doc []byte, container span, items []span, i int) []byte {
	switch {
	case len(items) == 1:
		return splice(doc, container.start+1, container.end-1, "")
	case i < len(items)-1:
		return splice(doc, items[i].start, items[i+1].start, "")
	default:
		return splice(doc, items[i-1].end, items[i].end, "")
	}
}

func spansOf(ms []member) []span {
	out := make([]span, len(ms))
	for i, m := range ms {
		out[i] = span{m.keyStart, m.valueEnd}
	}
	return out
}

func nest(path []string, value []byte) []byte {
	for i := len(path) - 1; i >= 0; i-- {
		k, _ := json.Marshal(path[i])
		value = []byte("{" + string(k) + ":" + string(value) + "}")
	}
	return value
}

func format(value []byte, indent, unit string, multi bool) []byte {
	var buf bytes.Buffer
	if multi {
		json.Indent(&buf, value, indent, unit)
	} else {
		json.Compact(&buf, value)
	}
	return buf.Bytes()
}

func multiline(doc []byte, obj int) bool {
	ms := members(doc, obj)
	if len(ms) == 0 {
		return true
	}
	return bytes.Contains(doc[obj+1:ms[0].keyStart], []byte("\n"))
}

func lineIndent(doc []byte, pos int) string {
	start := bytes.LastIndexByte(doc[:pos], '\n') + 1
	end := start
	for end < len(doc) && (doc[end] == ' ' || doc[end] == '\t') {
		end++
	}
	return string(doc[start:end])
}

func unit(doc []byte) string {
	for _, line := range bytes.Split(doc, []byte("\n")) {
		if n := len(line) - len(bytes.TrimLeft(line, " \t")); n > 0 && n < len(line) {
			return string(line[:n])
		}
	}
	return "  "
}

func splice(doc []byte, start, end int, text string) []byte {
	out := make([]byte, 0, len(doc)-(end-start)+len(text))
	out = append(out, doc[:start]...)
	out = append(out, text...)
	return append(out, doc[end:]...)
}

func skipWS(doc []byte, i int) int {
	for i < len(doc) && (doc[i] == ' ' || doc[i] == '\t' || doc[i] == '\n' || doc[i] == '\r') {
		i++
	}
	return i
}

// scanValue returns the end of the value starting at i; doc is already known to be valid JSON.
func scanValue(doc []byte, i int) int {
	switch doc[i] {
	case '"':
		for j := i + 1; ; j++ {
			switch doc[j] {
			case '\\':
				j++
			case '"':
				return j + 1
			}
		}
	case '{', '[':
		depth := 0
		for j := i; ; j++ {
			switch doc[j] {
			case '"':
				j = scanValue(doc, j) - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
	default:
		j := i
		for j < len(doc) && !strings.ContainsRune(",}] \t\r\n", rune(doc[j])) {
			j++
		}
		return j
	}
}
