// Package money keeps Ethiopian birr amounts as whole santim so that
// prices and totals never pick up floating point rounding errors.
package money

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Santim is one hundredth of a birr. All prices in Addis Eats use it.
type Santim int64

// Birr builds an amount from whole birr and santim, e.g. Birr(185, 50).
func Birr(birr, santim int64) Santim {
	return Santim(birr*100 + santim)
}

// ErrBadAmount is returned when a birr string cannot be parsed.
var ErrBadAmount = errors.New("money: amount must look like 185 or 185.50")

// Parse reads strings such as "185", "185.5" or "185.50" into santim.
// It refuses negative numbers and more than two decimal places.
func Parse(s string) (Santim, error) {
	s = strings.TrimSpace(s)
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || strings.HasPrefix(whole, "-") || strings.HasPrefix(whole, "+") {
		return 0, ErrBadAmount
	}
	b, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, ErrBadAmount
	}
	var c int64
	if hasDot {
		if len(frac) == 0 || len(frac) > 2 {
			return 0, ErrBadAmount
		}
		if len(frac) == 1 {
			frac += "0"
		}
		c, err = strconv.ParseInt(frac, 10, 64)
		if err != nil || c < 0 {
			return 0, ErrBadAmount
		}
	}
	return Birr(b, c), nil
}

// String formats the amount the way a receipt shows it: "ETB 185.50".
func (s Santim) String() string {
	sign := ""
	v := int64(s)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%sETB %d.%02d", sign, v/100, v%100)
}

// Times multiplies a unit price by a quantity.
func (s Santim) Times(qty int) Santim {
	return s * Santim(qty)
}
