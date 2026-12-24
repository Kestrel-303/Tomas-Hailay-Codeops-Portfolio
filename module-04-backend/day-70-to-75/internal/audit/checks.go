package audit

import (
	"fmt"
	"go/ast"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Finding is one coherence problem.
type Finding struct {
	Check string
	Where string
	What  string
}

// Options tunes the checks to a project.
type Options struct {
	// OwnershipFuncs are the method names that load a resource by path ID
	// and check the caller may touch it (e.g. orderFor, dishForWrite). A
	// handler that reads r.PathValue must call one of them.
	OwnershipFuncs []string
	// PublicPathReads are method names that read a path ID for a public
	// resource and need no ownership check (e.g. getDish).
	PublicPathReads []string
	// EnvDocs are files that must mention every env var (README.md,
	// .env.example). Missing files are reported.
	EnvDocs []string
}

// Check names, in report order.
const (
	CheckPathIDs   = "path-ids-checked"
	CheckStatus    = "status-only-in-errors-go"
	CheckLogKeys   = "log-keys-snake-case"
	CheckEndpoints = "no-hardcoded-urls-or-ports"
	CheckEnvDocs   = "env-vars-documented"
)

// Checks runs every coherence check and returns the findings, sorted.
func (p *Project) Checks(opt Options) []Finding {
	var out []Finding
	out = append(out, p.checkPathIDs(opt)...)
	out = append(out, p.checkStatusWrites()...)
	out = append(out, p.checkLogKeys()...)
	out = append(out, p.checkHardcoded()...)
	out = append(out, p.checkEnvDocs(opt)...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Check != out[j].Check {
			return order(out[i].Check) < order(out[j].Check)
		}
		return out[i].Where < out[j].Where
	})
	return out
}

func order(check string) int {
	for i, c := range []string{CheckPathIDs, CheckStatus, CheckLogKeys, CheckEndpoints, CheckEnvDocs} {
		if c == check {
			return i
		}
	}
	return 99
}

func (p *Project) where(n ast.Node) string {
	pos := p.fset.Position(n.Pos())
	rel := strings.TrimPrefix(strings.ReplaceAll(pos.Filename, "\\", "/"), strings.ReplaceAll(p.Root, "\\", "/")+"/")
	return fmt.Sprintf("%s:%d", rel, pos.Line)
}

// calledNames returns every function or method name called inside n.
func calledNames(n ast.Node) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(n, func(x ast.Node) bool {
		call, ok := x.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			names[fn.Name] = true
		case *ast.SelectorExpr:
			names[fn.Sel.Name] = true
		}
		return true
	})
	return names
}

// checkPathIDs: every handler reading a path ID calls an ownership func.
func (p *Project) checkPathIDs(opt Options) []Finding {
	var out []Finding
	allowed := map[string]bool{}
	for _, n := range append(append([]string{}, opt.OwnershipFuncs...), opt.PublicPathReads...) {
		allowed[n] = true
	}
	for _, rel := range p.sortedFiles("cmd/api/") {
		for _, decl := range p.files[rel].Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			calls := calledNames(fd.Body)
			if !calls["PathValue"] || allowed[fd.Name.Name] {
				continue
			}
			ok = false
			for _, own := range opt.OwnershipFuncs {
				if calls[own] {
					ok = true
				}
			}
			if !ok {
				out = append(out, Finding{CheckPathIDs, p.where(fd), fmt.Sprintf("%s reads a path ID without calling %s", fd.Name.Name, strings.Join(opt.OwnershipFuncs, " or "))})
			}
		}
	}
	return out
}

// checkStatusWrites: WriteHeader and http.Error only in errors.go.
func (p *Project) checkStatusWrites() []Finding {
	var out []Finding
	for _, rel := range p.sortedFiles("cmd/api/") {
		if rel == "cmd/api/errors.go" {
			continue
		}
		f := p.files[rel]
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			// A ResponseWriter wrapper's own WriteHeader method is plumbing.
			if fd.Name.Name == "WriteHeader" && fd.Recv != nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, _ := sel.X.(*ast.Ident)
				if sel.Sel.Name == "WriteHeader" || (sel.Sel.Name == "Error" && pkg != nil && pkg.Name == "http") {
					out = append(out, Finding{CheckStatus, p.where(call), p.source(call.Fun) + " outside errors.go"})
				}
				return true
			})
		}
	}
	return out
}

var snake = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

var logMethods = map[string]bool{"Debug": true, "Info": true, "Warn": true, "Error": true}

// checkLogKeys: string-literal keys in slog-style calls are snake_case.
// Calls look like log.Info("message", "key", value, "key2", value2).
func (p *Project) checkLogKeys() []Finding {
	var out []Finding
	for _, rel := range p.sortedFiles("") {
		ast.Inspect(p.files[rel], func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !logMethods[sel.Sel.Name] || len(call.Args) < 3 {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && (pkg.Name == "errors" || pkg.Name == "http" || pkg.Name == "t") {
				return true
			}
			if stringLit(call.Args[0]) == "" {
				return true
			}
			for i := 1; i < len(call.Args); i += 2 {
				key := stringLit(call.Args[i])
				if key != "" && !snake.MatchString(key) {
					out = append(out, Finding{CheckLogKeys, p.where(call.Args[i]), fmt.Sprintf("log key %q is not snake_case", key)})
				}
			}
			return true
		})
	}
	return out
}

var (
	urlLit  = regexp.MustCompile(`^https?://`)
	portLit = regexp.MustCompile(`^(localhost|127\.0\.0\.1|0\.0\.0\.0)?:\d{2,5}$`)
)

// checkHardcoded: URLs and ports belong in config.go only.
func (p *Project) checkHardcoded() []Finding {
	var out []Finding
	for _, rel := range p.sortedFiles("") {
		if strings.HasSuffix(rel, "/config.go") {
			continue
		}
		ast.Inspect(p.files[rel], func(n ast.Node) bool {
			// Doc comments and the like are not code.
			lit, ok := n.(*ast.BasicLit)
			if !ok {
				return true
			}
			s := stringLit(lit)
			if urlLit.MatchString(s) || portLit.MatchString(s) {
				out = append(out, Finding{CheckEndpoints, p.where(lit), fmt.Sprintf("hard-coded %q; read it from config", s)})
			}
			return true
		})
	}
	return out
}

// checkEnvDocs: every env var read in config.go is named in each doc file.
func (p *Project) checkEnvDocs(opt Options) []Finding {
	var out []Finding
	vars := p.envVars()
	for _, doc := range opt.EnvDocs {
		b, err := os.ReadFile(doc)
		if err != nil {
			out = append(out, Finding{CheckEnvDocs, doc, "cannot read: " + err.Error()})
			continue
		}
		text := string(b)
		for _, v := range vars {
			if !regexp.MustCompile(`\b` + v + `\b`).MatchString(text) {
				out = append(out, Finding{CheckEnvDocs, doc, v + " is read by config.go but not documented"})
			}
		}
	}
	return out
}
