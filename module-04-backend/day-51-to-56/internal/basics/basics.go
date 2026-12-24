// Package basics holds the Day 52 language exercises, each using a
// restaurant problem: slices, maps, structs, errors and goroutines.
package basics

import (
	"errors"
	"sort"
	"sync"

	"addiseats/day51to56/internal/money"
)

// VATRate is Ethiopia's standard VAT in basis points (15%).
const VATRate = 1500

// WithVAT adds VAT to a net amount, rounding half a santim up.
func WithVAT(net money.Santim) money.Santim {
	vat := (int64(net)*VATRate + 5000) / 10000
	return net + money.Santim(vat)
}

// ErrNoPeople is returned when a bill is split between zero people.
var ErrNoPeople = errors.New("basics: cannot split a bill between zero people")

// SplitBill divides a total between friends. Leftover santim go to the
// first people in the list, so the shares always add up to the total.
func SplitBill(total money.Santim, people int) ([]money.Santim, error) {
	if people <= 0 {
		return nil, ErrNoPeople
	}
	share := total / money.Santim(people)
	left := total % money.Santim(people)
	out := make([]money.Santim, people)
	for i := range out {
		out[i] = share
		if money.Santim(i) < left {
			out[i]++
		}
	}
	return out, nil
}

// Seller is a dish name with how many times it was ordered.
type Seller struct {
	Dish  string
	Count int
}

// TopSellers returns the n most ordered dishes. Ties are broken by name so
// the result does not depend on map iteration order.
func TopSellers(counts map[string]int, n int) []Seller {
	all := make([]Seller, 0, len(counts))
	for dish, c := range counts {
		all = append(all, Seller{Dish: dish, Count: c})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count
		}
		return all[i].Dish < all[j].Dish
	})
	if n < len(all) {
		all = all[:n]
	}
	return all
}

// CountOrders tallies dish IDs from many order batches at once, one
// goroutine per batch, with a mutex around the shared map.
func CountOrders(batches [][]string) map[string]int {
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		counts = make(map[string]int)
	)
	for _, batch := range batches {
		wg.Add(1)
		go func(b []string) {
			defer wg.Done()
			local := make(map[string]int)
			for _, id := range b {
				local[id]++
			}
			mu.Lock()
			for id, c := range local {
				counts[id] += c
			}
			mu.Unlock()
		}(batch)
	}
	wg.Wait()
	return counts
}
