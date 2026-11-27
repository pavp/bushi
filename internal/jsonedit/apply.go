package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

var ErrUnplannedChange = errors.New("edit result differs from the planned operations")

type opKind string

const (
	opSet      opKind = "set"
	opDelete   opKind = "delete"
	opAppend   opKind = "append"
	opDeleteAt opKind = "delete-at"
)

type Op struct {
	kind  opKind
	path  []string
	value []byte
	index int
}

func SetOp(path []string, value []byte) Op    { return Op{kind: opSet, path: path, value: value} }
func DeleteOp(path []string) Op               { return Op{kind: opDelete, path: path} }
func AppendOp(path []string, value []byte) Op { return Op{kind: opAppend, path: path, value: value} }
func DeleteAtOp(path []string, index int) Op  { return Op{kind: opDeleteAt, path: path, index: index} }

// Apply runs ops in order and returns the result only if, parsed, it differs from
// the parsed original by exactly those operations; this guards against editor bugs.
func Apply(doc []byte, ops []Op) ([]byte, error) {
	out := doc
	for _, op := range ops {
		var err error
		switch op.kind {
		case opSet:
			out, err = Set(out, op.path, op.value)
		case opDelete:
			out, _, err = Delete(out, op.path)
		case opAppend:
			out, err = Append(out, op.path, op.value)
		case opDeleteAt:
			out, err = DeleteAt(out, op.path, op.index)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := check(doc, out, ops); err != nil {
		return nil, err
	}
	return out, nil
}

func check(original, result []byte, ops []Op) error {
	want, err := decode(original)
	if err != nil {
		return err
	}
	for _, op := range ops {
		if want, err = applyTree(want, op); err != nil {
			return fmt.Errorf("%w: %v", ErrUnplannedChange, err)
		}
	}
	got, err := decode(result)
	if err != nil {
		return fmt.Errorf("%w: result: %v", ErrUnplannedChange, err)
	}
	if !reflect.DeepEqual(want, got) {
		return ErrUnplannedChange
	}
	return nil
}

func decode(doc []byte) (any, error) {
	if isBlank(doc) {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, ErrMalformed
	}
	return v, nil
}

func applyTree(root any, op Op) (any, error) {
	value, err := decode(op.value)
	if op.kind == opSet || op.kind == opAppend {
		if err != nil {
			return nil, err
		}
	}
	parent, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("root is not an object")
	}
	last := op.path[len(op.path)-1]
	for _, key := range op.path[:len(op.path)-1] {
		child, ok := parent[key].(map[string]any)
		if !ok {
			if op.kind == opDelete {
				return root, nil
			}
			child = map[string]any{}
			parent[key] = child
		}
		parent = child
	}
	switch op.kind {
	case opSet:
		parent[last] = value
	case opDelete:
		delete(parent, last)
	case opAppend:
		arr, _ := parent[last].([]any)
		parent[last] = append(arr, value)
	case opDeleteAt:
		arr, ok := parent[last].([]any)
		if !ok || op.index < 0 || op.index >= len(arr) {
			return nil, fmt.Errorf("no element %d", op.index)
		}
		parent[last] = append(arr[:op.index:op.index], arr[op.index+1:]...)
	}
	return root, nil
}
