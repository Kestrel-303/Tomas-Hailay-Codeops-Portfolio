package money

import (
	"fmt"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in      string
		want    Santim
		wantErr bool
	}{
		{"185", 18500, false},
		{"185.5", 18550, false},
		{"185.50", 18550, false},
		{" 0.05 ", 5, false},
		{"", 0, true},
		{"-3", 0, true},
		{"+3", 0, true},
		{"1.234", 0, true},
		{"1.", 0, true},
		{"abc", 0, true},
		{"1.-5", 0, true},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("Parse(%q) err = %v, wantErr %v", c.in, err, c.wantErr)
		}
		if got != c.want {
			t.Fatalf("Parse(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestStringAndTimes(t *testing.T) {
	if got := Birr(185, 50).String(); got != "ETB 185.50" {
		t.Fatalf("got %q", got)
	}
	if got := Santim(-5).String(); got != "-ETB 0.05" {
		t.Fatalf("got %q", got)
	}
	if got := Birr(120, 0).Times(3); got != Birr(360, 0) {
		t.Fatalf("got %d", got)
	}
}

func ExampleParse() {
	price, _ := Parse("185.5")
	fmt.Println(int64(price), price)
	// Output: 18550 ETB 185.50
}
