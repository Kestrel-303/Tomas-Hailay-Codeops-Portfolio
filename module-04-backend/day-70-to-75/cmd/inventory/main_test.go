package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunOnCleanAndDirtyFixtures(t *testing.T) {
	var out, errOut bytes.Buffer
	good := filepath.Join("..", "..", "internal", "audit", "testdata", "good")
	if code := run([]string{"-dir", good, "-own", "itemFor", "-public", ""}, &out, &errOut); code != 0 {
		t.Fatalf("clean fixture exit %d:\n%s%s", code, out.String(), errOut.String())
	}
	for _, want := range []string{"## Endpoints (2)", "| GET | `/v1/items/{id}` | \"item:read\" |", "1. `a.recoverer`", "`shop.Store` (2 methods)", "- PASS path-ids-checked"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("report missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	bad := filepath.Join("..", "..", "internal", "audit", "testdata", "bad")
	if code := run([]string{"-dir", bad, "-own", "itemFor"}, &out, &errOut); code != 1 {
		t.Fatalf("dirty fixture exit %d", code)
	}
	if !strings.Contains(out.String(), "- FAIL status-only-in-errors-go") {
		t.Fatalf("report:\n%s", out.String())
	}

	if code := run([]string{"-dir", filepath.Join("nope", "nope")}, &out, &errOut); code != 2 {
		t.Fatalf("missing dir exit %d", code)
	}
	if code := run([]string{"-unknown"}, &out, &errOut); code != 2 {
		t.Fatalf("bad flag exit %d", code)
	}
}
