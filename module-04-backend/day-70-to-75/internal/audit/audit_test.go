package audit

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, name string) *Project {
	t.Helper()
	p, err := Load(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInventory(t *testing.T) {
	inv := load(t, "good").Inventory()
	if fmt.Sprint(inv.Endpoints) != `[{GET /v1/health } {GET /v1/items/{id} "item:read"}]` {
		t.Fatalf("endpoints %v", inv.Endpoints)
	}
	if strings.Join(inv.Middleware, ",") != "a.recoverer,a.requestID,a.limitBody" {
		t.Fatalf("middleware %v", inv.Middleware)
	}
	if len(inv.Interfaces) != 1 || inv.Interfaces[0] != (Interface{Name: "Store", Package: "shop", Methods: 2}) {
		t.Fatalf("interfaces %+v", inv.Interfaces)
	}
	if strings.Join(inv.EnvVars, ",") != "CORS_ALLOWED_ORIGINS,PORT" {
		t.Fatalf("env %v", inv.EnvVars)
	}
}

func TestCleanProjectPasses(t *testing.T) {
	p := load(t, "good")
	findings := p.Checks(Options{OwnershipFuncs: []string{"itemFor"}, EnvDocs: []string{filepath.Join("testdata", "good", "README.md")}})
	if len(findings) != 0 {
		t.Fatalf("unexpected findings: %+v", findings)
	}
}

func TestDirtyProjectFailsEveryCheck(t *testing.T) {
	p := load(t, "bad")
	findings := p.Checks(Options{OwnershipFuncs: []string{"itemFor"}, EnvDocs: []string{filepath.Join("testdata", "bad", "README.md"), filepath.Join("testdata", "bad", ".env.example")}})
	got := map[string]int{}
	for _, f := range findings {
		got[f.Check]++
	}
	want := map[string]int{
		CheckPathIDs:   1, // getItem reads {id} without itemFor
		CheckStatus:    2, // http.Error and w.WriteHeader in handlers.go
		CheckLogKeys:   2, // requestId and item-id
		CheckEndpoints: 1, // the inventory URL
		CheckEnvDocs:   2, // SECRET_TOKEN missing from README, .env.example missing
	}
	for check, n := range want {
		if got[check] != n {
			t.Errorf("%s: got %d findings, want %d (%+v)", check, got[check], n, findings)
		}
	}
	if findings[0].Check != CheckPathIDs || !strings.HasPrefix(findings[0].Where, "cmd/api/handlers.go:") {
		t.Fatalf("findings not sorted or located: %+v", findings[0])
	}
}

func TestPublicPathReadsAreExempt(t *testing.T) {
	p := load(t, "bad")
	findings := p.Checks(Options{OwnershipFuncs: []string{"itemFor"}, PublicPathReads: []string{"getItem"}})
	for _, f := range findings {
		if f.Check == CheckPathIDs {
			t.Fatalf("public read flagged: %+v", f)
		}
	}
}

func TestMissingRoot(t *testing.T) {
	if _, err := Load(filepath.Join("testdata", "nope")); err == nil {
		t.Fatal("missing dir accepted")
	}
}
