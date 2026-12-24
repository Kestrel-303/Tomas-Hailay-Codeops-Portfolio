// Package menu describes the dishes a restaurant sells.
package menu

import (
	"sort"

	"addiseats/day51to56/internal/money"
)

// Dish is one item on the Addis Eats menu. The JSON tags are the wire
// format; Go field names stay idiomatic.
type Dish struct {
	ID         string       `json:"id"`
	Restaurant string       `json:"restaurant"`
	Name       string       `json:"name"`
	Category   string       `json:"category"`
	Price      money.Santim `json:"price_santim"`
	Available  bool         `json:"available"`
}

// Seed is the starter menu used by the first API and its tests.
func Seed() []Dish {
	return []Dish{
		{ID: "dsh_tibs", Restaurant: "Yod Abyssinia", Name: "Derek Tibs", Category: "mains", Price: money.Birr(320, 0), Available: true},
		{ID: "dsh_shiro", Restaurant: "Yod Abyssinia", Name: "Shiro Wot", Category: "mains", Price: money.Birr(180, 0), Available: true},
		{ID: "dsh_kitfo", Restaurant: "Kategna", Name: "Kitfo", Category: "mains", Price: money.Birr(410, 50), Available: true},
		{ID: "dsh_sambusa", Restaurant: "Kategna", Name: "Sambusa (3)", Category: "starters", Price: money.Birr(90, 0), Available: true},
		{ID: "dsh_buna", Restaurant: "Tomoca", Name: "Buna", Category: "drinks", Price: money.Birr(45, 0), Available: true},
		{ID: "dsh_tej", Restaurant: "Tomoca", Name: "Tej", Category: "drinks", Price: money.Birr(120, 0), Available: false},
	}
}

// ByCategory groups dishes by category, keeping each group sorted by name.
func ByCategory(dishes []Dish) map[string][]Dish {
	out := make(map[string][]Dish)
	for _, d := range dishes {
		out[d.Category] = append(out[d.Category], d)
	}
	for _, group := range out {
		sort.Slice(group, func(i, j int) bool { return group[i].Name < group[j].Name })
	}
	return out
}

// Available filters out dishes the kitchen cannot make today.
func Available(dishes []Dish) []Dish {
	out := make([]Dish, 0, len(dishes))
	for _, d := range dishes {
		if d.Available {
			out = append(out, d)
		}
	}
	return out
}
