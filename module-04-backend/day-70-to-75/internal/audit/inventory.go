// Package audit reads an Addis Eats style Go project and reports what it
// contains (endpoints, middleware, interfaces, configuration) and whether
// its parts agree with each other.
//
// It expects the layout the capstone uses: cmd/api holds routes.go with a
// table of {method, path} literals, a chain(mux, ...) call for global
// middleware, config.go reading environment variables, and errors.go as
// the only file writing status codes.
package audit

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Endpoint is one row of the routes table.
type Endpoint struct {
	Method string
	Path   string
	Auth   string // the action field, if any
}

// Interface is a named interface type and where it is declared.
type Interface struct {
	Name    string
	Package string
	Methods int
}

// Inventory is everything the audit found.
type Inventory struct {
	Endpoints  []Endpoint
	Middleware []string
	Interfaces []Interface
	EnvVars    []string
}

// Project is a parsed project directory.
type Project struct {
	Root  string
	fset  *token.FileSet
	files map[string]*ast.File // relative path -> AST, non-test files only
}

// Load parses every non-test .go file under root, skipping testdata and
// hidden folders.
func Load(root string) (*Project, error) {
	p := &Project{Root: root, fset: token.NewFileSet(), files: map[string]*ast.File{}}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(p.fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		p.files[filepath.ToSlash(rel)] = f
		return nil
	})
	return p, err
}

// sortedFiles returns relative paths in a stable order.
func (p *Project) sortedFiles(prefix string) []string {
	var out []string
	for rel := range p.files {
		if strings.HasPrefix(rel, prefix) {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

func (p *Project) source(n ast.Node) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, p.fset, n)
	return buf.String()
}

// Inventory collects endpoints, middleware, interfaces and env vars.
func (p *Project) Inventory() Inventory {
	var inv Inventory
	if f, ok := p.files["cmd/api/routes.go"]; ok {
		inv.Endpoints = p.endpoints(f)
		inv.Middleware = p.middleware(f)
	}
	for _, rel := range p.sortedFiles("internal/") {
		f := p.files[rel]
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if it, ok := ts.Type.(*ast.InterfaceType); ok && ts.Name.IsExported() {
				inv.Interfaces = append(inv.Interfaces, Interface{Name: ts.Name.Name, Package: f.Name.Name, Methods: len(it.Methods.List)})
			}
			return true
		})
	}
	inv.EnvVars = p.envVars()
	return inv
}

// endpoints reads composite literals that have both method and path keys.
func (p *Project) endpoints(f *ast.File) []Endpoint {
	var out []Endpoint
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		var e Endpoint
		for _, elt := range cl.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "method":
				e.Method = stringLit(kv.Value)
			case "path":
				e.Path = stringLit(kv.Value)
			case "action":
				e.Auth = p.source(kv.Value)
			}
		}
		if e.Method != "" && e.Path != "" {
			out = append(out, e)
		}
		return true
	})
	return out
}

// middleware returns the arguments of chain(mux, ...) after mux.
func (p *Project) middleware(f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		fn, ok := call.Fun.(*ast.Ident)
		first, ok2 := call.Args[0].(*ast.Ident)
		if !ok || !ok2 || fn.Name != "chain" || first.Name != "mux" {
			return true
		}
		for _, a := range call.Args[1:] {
			out = append(out, p.source(a))
		}
		return false
	})
	return out
}

var envName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,}$`)

// envVars finds UPPER_SNAKE string literals passed as the first argument
// of any call in cmd/api/config.go (getenv("X"), str("X", ...), and so on).
func (p *Project) envVars() []string {
	f, ok := p.files["cmd/api/config.go"]
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		if s := stringLit(call.Args[0]); envName.MatchString(s) {
			seen[s] = true
		}
		return true
	})
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func stringLit(e ast.Expr) string {
	bl, ok := e.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(bl.Value)
	if err != nil {
		return ""
	}
	return s
}
