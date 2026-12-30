package testreach

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

type visit struct {
	id      string
	startup bool
}

type walk struct {
	*Index
	dir   string
	base  map[string]bool // ids of the functions that run before any test
	seen  map[visit]bool
	found map[string]bool
}

// Reach lists the ids of what one top-level test of the package in dir depends on. profile and base are
// cover profiles, of that test alone and of a run of no test; testlog is the output of -test.testlogfile.
func (x *Index) Reach(dir, test string, profile, base, testlog io.Reader) ([]string, error) {
	if x.decls[declID(dir, test)] == nil {
		return nil, fmt.Errorf("no test %s in %s", test, dir)
	}
	started, blocks, err := x.covered(base, nil)
	if err != nil {
		return nil, err
	}
	ran, _, err := x.covered(profile, blocks)
	if err != nil {
		return nil, err
	}
	w := &walk{Index: x, dir: dir, base: started, seen: map[visit]bool{}, found: map[string]bool{}}
	w.follow(declID(dir, test), false)
	for id := range ran {
		w.follow(id, false)
	}
	// These run without a mention; an absent one is listed too, since adding it is a change.
	for pkg := range x.packages {
		pkgDir, _ := x.moduleDir(pkg)
		w.follow(declID(pkgDir, "init"), true)
	}
	w.follow(declID(dir, "TestMain"), true)
	w.found[startupItem] = true
	for id, decls := range x.decls {
		if slices.ContainsFunc(decls, (*decl).runsUnnamed) {
			w.follow(id, true)
		}
	}
	for id, decls := range x.decls {
		// A method can be called without a mention, as String is, so adding one to a reached type is a change.
		if w.found[id] && slices.ContainsFunc(decls, func(d *decl) bool { return d.kind == token.TYPE }) {
			w.found[methodsPrefix+strings.TrimPrefix(id, "decl:")] = true
		}
	}
	if err := w.opened(testlog); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(w.found)), nil
}

// startupItem lists what a module runs at its start that no item names while it does not exist: the variables
// without a name that run code, and the imports for their effects. methodsPrefix, before a type's directory and
// name, makes the item that lists its methods.
const startupItem, methodsPrefix = "startup:", "methods:"

// runsUnnamed reports whether d is a variable without a name whose value is more than a conversion such as
// (*T)(nil), which only asserts a type.
func (d *decl) runsUnnamed() (runs bool) {
	if d.test || d.kind != token.VAR || !strings.HasSuffix(d.id, ":_") {
		return false
	}
	ast.Inspect(d.node, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			_, conversion := call.Fun.(*ast.ParenExpr)
			runs = runs || !conversion
		}
		return !runs
	})
	return runs
}

// listed gives what startupItem or a methods item lists.
func (x *Index) listed(id string) (names []string) {
	if typ, ok := strings.CutPrefix(id, methodsPrefix); ok {
		dir, name, _ := strings.Cut(typ, ":")
		return slices.Clone(x.methods[dir+":("+name+")"])
	}
	if id != startupItem {
		return nil
	}
	for _, f := range x.files {
		for _, spec := range f.syntax.Imports {
			if !f.test && spec.Name != nil && spec.Name.Name == "_" {
				names = append(names, spec.Path.Value)
			}
		}
		for _, d := range f.decls {
			if d.runsUnnamed() {
				names = append(names, d.id+" "+d.tokens())
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// follow reaches an item and what it mentions. startup says that it runs before any test, when coverage
// cannot tell which of the functions it mentions ran.
func (w *walk) follow(id string, startup bool) {
	if w.seen[visit{id, startup}] {
		return
	}
	w.seen[visit{id, startup}], w.found[id] = true, true
	for _, d := range w.decls[id] {
		if d.test && d.dir != w.dir {
			continue
		}
		for _, file := range d.embeds {
			w.found[file] = true
		}
		early := d.kind == token.VAR || startup && d.kind == token.FUNC
		for _, to := range d.mentions {
			if slices.ContainsFunc(w.decls[to], func(t *decl) bool {
				if t.test {
					return d.test
				}
				fn, ok := t.node.(*ast.FuncDecl)
				return !ok || w.base[to] || early && fn.Recv == nil
			}) {
				w.follow(to, early)
			}
		}
	}
}

// covered lists the ids of the declarations holding a block that ran and is not in skip, and those blocks.
func (x *Index) covered(profile io.Reader, skip map[string]bool) (ids, blocks map[string]bool, err error) {
	ids, blocks = map[string]bool{}, map[string]bool{}
	lines := bufio.NewScanner(profile)
	for lines.Scan() {
		block, _, _ := strings.Cut(lines.Text(), " ")
		if block == "mode:" || strings.HasSuffix(lines.Text(), " 0") || skip[block] {
			continue
		}
		id := x.declAt(block)
		if id == "" {
			return nil, nil, fmt.Errorf("cover profile does not match the module: %q", lines.Text())
		}
		ids[id], blocks[block] = true, true
	}
	return ids, blocks, lines.Err()
}

// declAt finds the declaration that a block such as "module/dir/file.go:3.14,5.2" starts in.
func (x *Index) declAt(block string) string {
	name, span, _ := strings.Cut(block, ":")
	name, _ = x.moduleDir(name)
	f, line, column := x.files[name], 0, 0
	if _, err := fmt.Sscanf(span, "%d.%d,", &line, &column); err != nil || f == nil || line < 1 || line > f.pos.LineCount() {
		return ""
	}
	at := f.pos.LineStart(line) + token.Pos(column-1)
	for _, d := range f.decls {
		if d.node.Pos() <= at && at < d.node.End() {
			return d.id
		}
	}
	return ""
}

// opened reaches what a test log names inside root, whichever spelling of root the test used.
func (w *walk) opened(testlog io.Reader) error {
	resolved, err := filepath.EvalSymlinks(w.root)
	if err != nil {
		return err
	}
	cwd := filepath.Join(w.root, w.dir)
	lines := bufio.NewScanner(testlog)
	for lines.Scan() {
		op, name, _ := strings.Cut(lines.Text(), " ")
		if !filepath.IsAbs(name) {
			name = filepath.Join(cwd, name)
		}
		if op == "chdir" {
			cwd = name
		}
		if op != "open" && op != "stat" {
			continue
		}
		for _, root := range []string{w.root, resolved} {
			rel, err := filepath.Rel(root, name)
			top, _, _ := strings.Cut(rel, "/")
			if err == nil && filepath.IsLocal(rel) && top != ".git" && top != ".bushi" {
				w.found["file:"+rel] = true
			}
		}
	}
	return lines.Err()
}
