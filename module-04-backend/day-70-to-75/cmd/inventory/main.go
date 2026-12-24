// Command inventory audits an Addis Eats style project: it prints the
// endpoint, middleware, interface and configuration inventory as
// Markdown, runs the coherence checks, and exits 1 if any check fails.
//
//	go run ./cmd/inventory -dir ../day-57-to-63 -own orderFor,dishForWrite -public getDish -docs README.md
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"addiseats/day70to75/internal/audit"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inventory", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "project root (the folder holding cmd/api)")
	own := fs.String("own", "orderFor,dishForWrite", "comma-separated ownership-check method names")
	public := fs.String("public", "getDish", "comma-separated handlers that read a public resource by ID")
	docs := fs.String("docs", "README.md", "comma-separated files, relative to -dir, that must name every env var")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	p, err := audit.Load(*dir)
	if err != nil {
		fmt.Fprintln(stderr, "load:", err)
		return 2
	}
	inv := p.Inventory()
	var docPaths []string
	for _, d := range split(*docs) {
		docPaths = append(docPaths, filepath.Join(*dir, d))
	}
	findings := p.Checks(audit.Options{OwnershipFuncs: split(*own), PublicPathReads: split(*public), EnvDocs: docPaths})

	fmt.Fprintf(stdout, "# Integration audit: %s\n\n", *dir)
	fmt.Fprintf(stdout, "## Endpoints (%d)\n\n| Method | Path | Action |\n|---|---|---|\n", len(inv.Endpoints))
	for _, e := range inv.Endpoints {
		action := e.Auth
		if action == "" {
			action = "public"
		}
		fmt.Fprintf(stdout, "| %s | `%s` | %s |\n", e.Method, e.Path, action)
	}
	fmt.Fprintf(stdout, "\n## Global middleware, outermost first (%d)\n\n", len(inv.Middleware))
	for i, m := range inv.Middleware {
		fmt.Fprintf(stdout, "%d. `%s`\n", i+1, m)
	}
	fmt.Fprintf(stdout, "\n## Interfaces (%d)\n\n", len(inv.Interfaces))
	for _, it := range inv.Interfaces {
		fmt.Fprintf(stdout, "- `%s.%s` (%d methods)\n", it.Package, it.Name, it.Methods)
	}
	fmt.Fprintf(stdout, "\n## Environment variables (%d)\n\n", len(inv.EnvVars))
	for _, v := range inv.EnvVars {
		fmt.Fprintf(stdout, "- `%s`\n", v)
	}

	fmt.Fprintf(stdout, "\n## Coherence checks\n\n")
	failed := map[string][]audit.Finding{}
	for _, f := range findings {
		failed[f.Check] = append(failed[f.Check], f)
	}
	for _, c := range []string{audit.CheckPathIDs, audit.CheckStatus, audit.CheckLogKeys, audit.CheckEndpoints, audit.CheckEnvDocs} {
		if len(failed[c]) == 0 {
			fmt.Fprintf(stdout, "- PASS %s\n", c)
			continue
		}
		fmt.Fprintf(stdout, "- FAIL %s\n", c)
		for _, f := range failed[c] {
			fmt.Fprintf(stdout, "  - %s: %s\n", f.Where, f.What)
		}
	}
	if len(findings) > 0 {
		return 1
	}
	return 0
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
