// Package testreach tells which declarations and files one Go test depends on, so that a test whose
// dependencies did not change since it passed can be skipped.
package testreach

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	moduleLine    = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	versionSuffix = regexp.MustCompile(`[./]v\d+$`)
	typeName      = regexp.MustCompile(`[\w\pL]+`) // the first in a receiver such as *memo[K, V]
	embedPattern  = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|\\S+")
)

// Index holds the top-level declarations of a module. It is not safe for concurrent use.
type Index struct {
	root, module string
	decls        map[string][]*decl  // by item id; build-tagged files and init functions share one
	files        map[string]*source  // by path from root
	packages     map[string]string   // package name by import path
	methods      map[string][]string // ids by "dir:(Type)" and, for methods of test files, by "dir:.name"
	hashes       map[string]string   // by item id
}

type source struct {
	dir     string
	test    bool
	text    []byte
	syntax  *ast.File
	pos     *token.File
	imports map[string]string // path by local name
	decls   []*decl
}

type decl struct {
	*source
	id         string
	node       ast.Node
	kind       token.Token
	directives []string // the //go: lines of its doc and of its file's header
	mentions   []string // item ids
	uses       []string // the imports it mentions, as "name path"
	embeds     []string // file ids that its //go:embed patterns match
}

// Load indexes every .go file of the module at root.
func Load(root string) (*Index, error) {
	root, err := filepath.Abs(root)
	mod, readErr := os.ReadFile(filepath.Join(root, "go.mod"))
	module := moduleLine.FindSubmatch(mod)
	if err != nil || module == nil {
		return nil, cmp.Or(err, readErr, fmt.Errorf("%s/go.mod has no module line", root))
	}
	x := &Index{root: root, module: string(module[1]), decls: map[string][]*decl{}, files: map[string]*source{},
		packages: map[string]string{}, methods: map[string][]string{}, hashes: map[string]string{}}
	positions := token.NewFileSet()
	err = fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, err error) error {
		base := path.Base(name)
		if err != nil {
			return err
		}
		if entry.IsDir() && name != "." && (base == "testdata" || base == "node_modules" || base[0] == '.') {
			return fs.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(base, ".go") {
			return nil
		}
		text, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return err
		}
		syntax, err := parser.ParseFile(positions, name, text, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		x.files[name] = &source{dir: path.Dir(name), test: strings.HasSuffix(name, "_test.go"), text: text,
			syntax: syntax, pos: positions.File(syntax.Package), imports: map[string]string{}}
		x.add(x.files[name])
		return nil
	})
	for _, f := range x.files {
		for _, spec := range f.syntax.Imports {
			target, _ := strconv.Unquote(spec.Path.Value)
			name := cmp.Or(x.packages[target], path.Base(versionSuffix.ReplaceAllString(target, "")))
			if spec.Name != nil {
				name = spec.Name.Name
			}
			f.imports[name] = target
		}
		for _, d := range f.decls {
			x.resolve(d)
		}
	}
	return x, err
}

func (x *Index) add(f *source) {
	if pkg := path.Join(x.module, f.dir); !f.test || x.packages[pkg] == "" {
		x.packages[pkg] = f.syntax.Name.Name
	}
	declare := func(name string, kind token.Token, node ast.Node, docs ...*ast.CommentGroup) {
		d := &decl{source: f, id: declID(f.dir, name), node: node, kind: kind}
		for _, group := range f.syntax.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:") && (group.Pos() < f.syntax.Package || slices.Contains(docs, group)) {
					d.directives = append(d.directives, comment.Text)
				}
			}
		}
		x.decls[d.id] = append(x.decls[d.id], d)
		f.decls = append(f.decls, d)
	}
	for _, node := range f.syntax.Decls {
		switch node := node.(type) {
		case *ast.FuncDecl:
			name := node.Name.Name
			if node.Recv != nil {
				receiver := "(" + typeName.FindString(types.ExprString(node.Recv.List[0].Type)) + ")"
				name = receiver + "." + name
				x.methods[f.dir+":"+receiver] = append(x.methods[f.dir+":"+receiver], declID(f.dir, name))
				if f.test {
					key := f.dir + ":." + node.Name.Name
					x.methods[key] = append(x.methods[key], declID(f.dir, name))
				}
			}
			declare(name, token.FUNC, node, node.Doc)
		case *ast.GenDecl:
			for _, spec := range node.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					declare(spec.Name.Name, token.TYPE, spec, node.Doc, spec.Doc)
				case *ast.ValueSpec:
					var whole ast.Node = spec
					if node.Tok == token.CONST { // iota makes each constant depend on its group
						whole = node
					}
					for _, name := range spec.Names {
						declare(name.Name, node.Tok, whole, node.Doc, spec.Doc)
					}
				}
			}
		}
	}
}

func declID(dir, name string) string { return "decl:" + dir + ":" + name }

// moduleDir is the path from root that an import path of this module names.
func (x *Index) moduleDir(importPath string) (string, bool) {
	if importPath == x.module {
		return ".", true
	}
	return strings.CutPrefix(importPath, x.module+"/")
}

// resolve fills what d mentions. Names are matched without scopes, so a shadowed name adds a dependency.
func (x *Index) resolve(d *decl) {
	ids, uses := map[string]bool{}, map[string]bool{}
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			ids[declID(d.dir, n.Name)] = true
			if dir, ok := x.moduleDir(d.imports["."]); ok {
				ids[declID(dir, n.Name)] = true
			}
		case *ast.SelectorExpr:
			if q, ok := n.X.(*ast.Ident); ok && d.imports[q.Name] != "" {
				uses[q.Name+" "+d.imports[q.Name]] = true
				if dir, ok := x.moduleDir(d.imports[q.Name]); ok {
					ids[declID(dir, n.Sel.Name)] = true
				}
			}
			if d.test {
				for _, id := range x.methods[d.dir+":."+n.Sel.Name] {
					ids[id] = true
				}
			}
			ast.Inspect(n.X, visit)
			return false
		}
		return true
	}
	ast.Inspect(d.node, visit)
	if spec, ok := d.node.(*ast.TypeSpec); ok {
		for _, id := range x.methods[d.dir+":("+spec.Name.Name+")"] {
			ids[id] = true
		}
	}
	maps.DeleteFunc(ids, func(id string, _ bool) bool { return x.decls[id] == nil })
	d.mentions, d.uses = slices.Collect(maps.Keys(ids)), slices.Sorted(maps.Keys(uses))
	for _, line := range d.directives {
		if patterns, ok := strings.CutPrefix(line, "//go:embed "); ok {
			for _, pattern := range embedPattern.FindAllString(patterns, -1) {
				d.embeds = append(d.embeds, x.embedded(d.dir, strings.Trim(pattern, "\"`"))...)
			}
		}
	}
}

// embedded lists the files a pattern matches; as in go:embed, a directory leaves out names starting with . or _.
func (x *Index) embedded(dir, pattern string) (ids []string) {
	pattern, all := strings.CutPrefix(pattern, "all:")
	root := os.DirFS(x.root)
	matches, _ := fs.Glob(root, path.Join(dir, pattern))
	for _, match := range matches {
		_ = fs.WalkDir(root, match, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			hidden := name != match && !all && strings.ContainsAny(path.Base(name)[:1], "._")
			if hidden && entry.IsDir() {
				return fs.SkipDir
			}
			if !hidden && !entry.IsDir() {
				ids = append(ids, "file:"+name)
			}
			return nil
		})
	}
	return ids
}

// Hash identifies the current content of items; a declaration or file that does not exist counts as missing.
func (x *Index) Hash(items []string) string {
	sum := sha256.New()
	for _, id := range items {
		if x.hashes[id] == "" {
			x.hashes[id] = x.hashItem(id)
		}
		io.WriteString(sum, id+" "+x.hashes[id]+"\n")
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}

func (x *Index) hashItem(id string) string {
	parts := append([]string{"missing"}, x.listed(id)...)
	if name, ok := strings.CutPrefix(id, "file:"); ok {
		name = filepath.Join(x.root, name)
		if entries, err := os.ReadDir(name); err == nil {
			parts[0] = "directory"
			for _, entry := range entries {
				parts = append(parts, entry.Name())
			}
		} else if content, err := os.ReadFile(name); err == nil {
			parts[0] = "file " + string(content)
		}
	}
	for _, d := range x.decls[id] {
		parts = append(parts, d.tokens())
	}
	slices.Sort(parts)
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q", parts)))
}

// tokens spells d and what gives it its meaning, without comments, layout or position.
func (d *decl) tokens() string {
	out := fmt.Appendf(nil, "%s %q %q %q", d.kind, d.directives, d.uses, d.embeds)
	text := d.text[d.pos.Offset(d.node.Pos()):d.pos.Offset(d.node.End())]
	var tokens scanner.Scanner
	tokens.Init(token.NewFileSet().AddFile("", -1, len(text)), text, nil, 0)
	for {
		_, kind, literal := tokens.Scan()
		if kind == token.EOF {
			return string(out)
		}
		if kind != token.SEMICOLON { // its literal tells a written one from a line end
			out = append(out, literal...)
		}
		out = append(append(out, ' '), kind.String()+" "...)
	}
}
