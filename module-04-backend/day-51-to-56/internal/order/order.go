// Package order holds the order model and the rules for building one
// from what the customer sent.
package order

import (
	"errors"
	"fmt"
	"time"

	"addiseats/day51to56/internal/menu"
	"addiseats/day51to56/internal/money"
)

// Line is one dish in an order. Price is copied from the menu when the
// order is placed so later menu changes do not alter old receipts.
type Line struct {
	DishID    string       `json:"dish_id"`
	Name      string       `json:"name"`
	Quantity  int          `json:"quantity"`
	UnitPrice money.Santim `json:"unit_price_santim"`
}

// Order is what the API returns for POST /orders and GET /orders/{id}.
type Order struct {
	ID        string       `json:"id"`
	Status    string       `json:"status"`
	Lines     []Line       `json:"lines"`
	Total     money.Santim `json:"total_santim"`
	CreatedAt time.Time    `json:"created_at"`
}

// Request is the body of POST /orders.
type Request struct {
	Items []struct {
		DishID   string `json:"dish_id"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
}

// Errors returned by Build. The handler turns them into 400 responses.
var (
	ErrEmpty       = errors.New("an order needs at least one item")
	ErrUnknownDish = errors.New("unknown dish")
	ErrUnavailable = errors.New("dish is not available today")
	ErrQuantity    = errors.New("quantity must be between 1 and 20")
)

// Build checks the request against the menu and prices it. The client
// never sends prices; they always come from the menu.
func Build(req Request, lookup func(id string) (menu.Dish, bool)) ([]Line, money.Santim, error) {
	if len(req.Items) == 0 {
		return nil, 0, ErrEmpty
	}
	lines := make([]Line, 0, len(req.Items))
	var total money.Santim
	for _, it := range req.Items {
		if it.Quantity < 1 || it.Quantity > 20 {
			return nil, 0, fmt.Errorf("%s: %w", it.DishID, ErrQuantity)
		}
		d, ok := lookup(it.DishID)
		if !ok {
			return nil, 0, fmt.Errorf("%s: %w", it.DishID, ErrUnknownDish)
		}
		if !d.Available {
			return nil, 0, fmt.Errorf("%s: %w", it.DishID, ErrUnavailable)
		}
		lines = append(lines, Line{DishID: d.ID, Name: d.Name, Quantity: it.Quantity, UnitPrice: d.Price})
		total += d.Price.Times(it.Quantity)
	}
	return lines, total, nil
}
