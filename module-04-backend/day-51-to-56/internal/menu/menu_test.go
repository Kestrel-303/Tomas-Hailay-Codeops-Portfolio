package menu

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestByCategory(t *testing.T) {
	groups := ByCategory(Seed())
	mains := groups["mains"]
	if len(mains) != 3 {
		t.Fatalf("want 3 mains, got %d", len(mains))
	}
	if mains[0].Name != "Derek Tibs" || mains[2].Name != "Shiro Wot" {
		t.Fatalf("mains not sorted: %+v", mains)
	}
}

func TestAvailable(t *testing.T) {
	for _, d := range Available(Seed()) {
		if !d.Available {
			t.Fatalf("%s should have been filtered", d.ID)
		}
	}
}

func TestDishJSONUsesSnakeCase(t *testing.T) {
	b, err := json.Marshal(Seed()[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"price_santim":32000`, `"restaurant":"Yod Abyssinia"`} {
		if !strings.Contains(string(b), key) {
			t.Fatalf("missing %s in %s", key, b)
		}
	}
}
