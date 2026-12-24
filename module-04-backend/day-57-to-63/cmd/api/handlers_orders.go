package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"addiseats/day57to63/internal/menu"
	"addiseats/day57to63/internal/order"
)

const (
	maxOrderLines = 20
	maxQuantity   = 20
)

type createOrderRequest struct {
	Items []struct {
		DishID   string `json:"dish_id"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
	DeliveryAddress string `json:"delivery_address"`
	PaymentMethod   string `json:"payment_method"`
	Note            string `json:"note"`
}

// createOrder prices the order on the server. The body carries dish IDs
// and quantities only; unknown fields such as total_santim are refused.
func (a *app) createOrder(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	var req createOrderRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	req.DeliveryAddress = strings.TrimSpace(req.DeliveryAddress)

	var v validator
	v.check(len(req.Items) >= 1 && len(req.Items) <= maxOrderLines, "items", fmt.Sprintf("must have between 1 and %d lines", maxOrderLines))
	n := utf8.RuneCountInString(req.DeliveryAddress)
	v.check(n >= 5 && n <= 200, "delivery_address", "must be between 5 and 200 characters")
	v.check(req.PaymentMethod == "telebirr" || req.PaymentMethod == "cash", "payment_method", "must be telebirr or cash")
	v.check(utf8.RuneCountInString(req.Note) <= 200, "note", "must be at most 200 characters")

	var (
		items      []order.Item
		subtotal   int64
		restaurant string
		seen       = map[string]bool{}
	)
	for i, it := range req.Items {
		field := fmt.Sprintf("items[%d]", i)
		v.check(it.Quantity >= 1 && it.Quantity <= maxQuantity, field+".quantity", fmt.Sprintf("must be between 1 and %d", maxQuantity))
		v.check(!seen[it.DishID], field+".dish_id", "appears twice; raise the quantity instead")
		seen[it.DishID] = true
		d, err := a.menu.Get(it.DishID)
		if errors.Is(err, menu.ErrNotFound) {
			v.check(false, field+".dish_id", "no such dish")
			continue
		} else if err != nil {
			return err
		}
		v.check(d.Available, field+".dish_id", "is not available right now")
		if restaurant == "" {
			restaurant = d.RestaurantID
		}
		v.check(d.RestaurantID == restaurant, field+".dish_id", "all dishes must come from one restaurant")
		if it.Quantity >= 1 && it.Quantity <= maxQuantity {
			line := d.PriceSantim * int64(it.Quantity)
			items = append(items, order.Item{DishID: d.ID, Name: d.Name, Quantity: it.Quantity, UnitPriceSantim: d.PriceSantim, LineTotalSantim: line})
			subtotal += line
		}
	}
	if err := v.err(); err != nil {
		return err
	}

	now := a.now()
	o, err := a.orders.Create(order.Order{
		CustomerID:        p.ID,
		RestaurantID:      restaurant,
		Status:            order.Placed,
		Items:             items,
		SubtotalSantim:    subtotal,
		DeliveryFeeSantim: a.cfg.DeliveryFeeSantim,
		TotalSantim:       subtotal + a.cfg.DeliveryFeeSantim,
		PaymentMethod:     req.PaymentMethod,
		DeliveryAddress:   req.DeliveryAddress,
		Note:              strings.TrimSpace(req.Note),
		CreatedAt:         now,
		UpdatedAt:         now,
	})
	if err != nil {
		return err
	}
	return a.created(w, "/v1/orders/"+o.ID, o)
}

// listOrders returns only orders the caller can see (order.CanSee).
func (a *app) listOrders(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	var v validator
	status := order.Status(r.URL.Query().Get("status"))
	v.check(status == "" || order.ValidStatus(status), "status", "is not a known order status")
	page, per := parsePage(r, &v)
	if err := v.err(); err != nil {
		return err
	}
	viewer := viewerOf(p)
	items, total := a.orders.List(func(o order.Order) bool { return order.CanSee(o, viewer) }, status, page, per)
	return a.ok(w, http.StatusOK, items, newPageMeta(page, per, total))
}

func (a *app) getOrder(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	o, err := a.orderFor(p, r.PathValue("id"))
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, o, nil)
}

type updateOrderRequest struct {
	Status order.Status `json:"status"`
}

// updateOrderStatus is PATCH /v1/orders/{id}. Only the status can change,
// and only along the transition table for the caller's role.
func (a *app) updateOrderStatus(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	id := r.PathValue("id")
	if _, err := a.orderFor(p, id); err != nil {
		return err
	}
	var req updateOrderRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if !order.ValidStatus(req.Status) {
		return errValidation(map[string]string{"status": "is not a known order status"})
	}
	viewer := viewerOf(p)
	o, err := a.orders.Update(id, func(o *order.Order) error {
		// Checked again under the lock: a courier could have claimed the
		// order between orderFor and now.
		if !order.CanSee(*o, viewer) {
			return order.ErrNotFound
		}
		return order.Advance(o, req.Status, viewer, a.now())
	})
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, o, nil)
}

// orderFor is the only way handlers load an order by path ID. An order
// the caller cannot see answers 404, the same as one that does not exist,
// so IDs cannot be probed.
func (a *app) orderFor(p principal, id string) (order.Order, error) {
	o, err := a.orders.Get(id)
	if err != nil {
		return order.Order{}, err
	}
	if !order.CanSee(o, viewerOf(p)) {
		return order.Order{}, order.ErrNotFound
	}
	return o, nil
}

func viewerOf(p principal) order.Viewer {
	return order.Viewer{ID: p.ID, Role: p.Role, RestaurantID: p.RestaurantID}
}
