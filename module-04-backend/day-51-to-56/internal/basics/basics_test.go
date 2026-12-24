package basics

import (
	"errors"
	"fmt"
	"testing"

	"addiseats/day51to56/internal/money"
)

func TestWithVAT(t *testing.T) {
	if got := WithVAT(money.Birr(100, 0)); got != money.Birr(115, 0) {
		t.Fatalf("got %v", got)
	}
	// 0.03 * 15% = 0.45 santim, rounds to 0
	if got := WithVAT(3); got != 3 {
		t.Fatalf("got %v", got)
	}
	// 0.10 * 15% = 1.5 santim, rounds up to 2
	if got := WithVAT(10); got != 12 {
		t.Fatalf("got %v", got)
	}
}

func TestSplitBill(t *testing.T) {
	shares, err := SplitBill(1000, 3)
	if err != nil {
		t.Fatal(err)
	}
	var sum money.Santim
	for _, s := range shares {
		sum += s
	}
	if sum != 1000 || shares[0] != 334 || shares[2] != 333 {
		t.Fatalf("got %v", shares)
	}
	if _, err := SplitBill(1000, 0); !errors.Is(err, ErrNoPeople) {
		t.Fatalf("want ErrNoPeople, got %v", err)
	}
}

func TestTopSellers(t *testing.T) {
	got := TopSellers(map[string]int{"kitfo": 5, "tibs": 9, "shiro": 5, "buna": 1}, 3)
	want := []Seller{{"tibs", 9}, {"kitfo", 5}, {"shiro", 5}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestCountOrders(t *testing.T) {
	batches := [][]string{{"tibs", "buna"}, {"tibs"}, {"kitfo", "tibs", "buna"}}
	got := CountOrders(batches)
	if got["tibs"] != 3 || got["buna"] != 2 || got["kitfo"] != 1 {
		t.Fatalf("got %v", got)
	}
}

func ExampleSplitBill() {
	shares, _ := SplitBill(money.Birr(100, 0), 3)
	fmt.Println(shares)
	// Output: [ETB 33.34 ETB 33.33 ETB 33.33]
}
