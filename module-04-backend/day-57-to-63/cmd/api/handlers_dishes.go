package main

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"addiseats/day57to63/internal/menu"
	"addiseats/day57to63/internal/user"
)

const (
	minPriceSantim = 100        // 1 birr
	maxPriceSantim = 10_000_000 // 100,000 birr
)

// listDishes is public. Filters: category, restaurant_id, available, q.
func (a *app) listDishes(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var v validator
	f := menu.Filter{
		Category:     q.Get("category"),
		RestaurantID: q.Get("restaurant_id"),
		Query:        q.Get("q"),
	}
	v.check(f.Category == "" || menu.ValidCategory(f.Category), "category", "must be one of "+strings.Join(menu.Categories, ", "))
	v.check(utf8.RuneCountInString(f.Query) <= 100, "q", "must be at most 100 characters")
	if raw := q.Get("available"); raw != "" {
		b, err := strconv.ParseBool(raw)
		v.check(err == nil, "available", "must be true or false")
		f.Available = &b
	}
	f.Page, f.PerPage = parsePage(r, &v)
	if err := v.err(); err != nil {
		return err
	}
	items, total := a.menu.List(f)
	return a.ok(w, http.StatusOK, items, newPageMeta(f.Page, f.PerPage, total))
}

func (a *app) getDish(w http.ResponseWriter, r *http.Request) error {
	d, err := a.menu.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, d, nil)
}

type createDishRequest struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Category     string `json:"category"`
	PriceSantim  int64  `json:"price_santim"`
	Available    *bool  `json:"available"`
	RestaurantID string `json:"restaurant_id"`
}

// createDish: a restaurant always creates for its own restaurant; only an
// admin names the restaurant in the body.
func (a *app) createDish(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	var req createDishRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	req.Name = strings.TrimSpace(req.Name)

	var v validator
	checkDishFields(&v, &req.Name, &req.Description, &req.Category, &req.PriceSantim)
	v.check(req.Name != "", "name", "is required")
	v.check(req.Category != "", "category", "is required")
	v.check(req.PriceSantim != 0, "price_santim", "is required")
	restaurantID := p.RestaurantID
	if p.Role == user.Admin {
		v.check(strings.HasPrefix(req.RestaurantID, "rst_"), "restaurant_id", "is required for admins and must start with rst_")
		restaurantID = req.RestaurantID
	} else {
		v.check(req.RestaurantID == "", "restaurant_id", "is set from your account; leave it out")
	}
	if err := v.err(); err != nil {
		return err
	}
	available := true
	if req.Available != nil {
		available = *req.Available
	}
	d, err := a.menu.Create(menu.Dish{
		RestaurantID: restaurantID,
		Name:         req.Name,
		Description:  strings.TrimSpace(req.Description),
		Category:     req.Category,
		PriceSantim:  req.PriceSantim,
		Available:    available,
	})
	if err != nil {
		return err
	}
	return a.created(w, "/v1/dishes/"+d.ID, d)
}

type updateDishRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Category    *string `json:"category"`
	PriceSantim *int64  `json:"price_santim"`
	Available   *bool   `json:"available"`
}

// updateDish is a partial update. Dishes are public, so another
// restaurant's dish answers 403 (its existence is no secret).
func (a *app) updateDish(w http.ResponseWriter, r *http.Request) error {
	p, _ := principalFrom(r.Context())
	if _, err := a.dishForWrite(p, r.PathValue("id")); err != nil {
		return err
	}
	var req updateDishRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	var v validator
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
		v.check(*req.Name != "", "name", "cannot be empty")
	}
	checkDishFields(&v, req.Name, req.Description, req.Category, req.PriceSantim)
	v.check(req.Name != nil || req.Description != nil || req.Category != nil || req.PriceSantim != nil || req.Available != nil, "body", "send at least one field to change")
	if err := v.err(); err != nil {
		return err
	}
	d, err := a.menu.Update(r.PathValue("id"), func(d *menu.Dish) error {
		if req.Name != nil {
			d.Name = *req.Name
		}
		if req.Description != nil {
			d.Description = strings.TrimSpace(*req.Description)
		}
		if req.Category != nil {
			d.Category = *req.Category
		}
		if req.PriceSantim != nil {
			d.PriceSantim = *req.PriceSantim
		}
		if req.Available != nil {
			d.Available = *req.Available
		}
		return nil
	})
	if err != nil {
		return err
	}
	return a.ok(w, http.StatusOK, d, nil)
}

// dishForWrite loads a dish the caller may change: admins any, a
// restaurant only its own.
func (a *app) dishForWrite(p principal, id string) (menu.Dish, error) {
	d, err := a.menu.Get(id)
	if err != nil {
		return menu.Dish{}, err
	}
	if p.Role != user.Admin && d.RestaurantID != p.RestaurantID {
		return menu.Dish{}, errForbidden("this dish belongs to another restaurant")
	}
	return d, nil
}

// checkDishFields validates whichever fields are present (nil = absent).
func checkDishFields(v *validator, name, description, category *string, price *int64) {
	if name != nil {
		v.check(utf8.RuneCountInString(*name) <= 80, "name", "must be at most 80 characters")
	}
	if description != nil {
		v.check(utf8.RuneCountInString(*description) <= 500, "description", "must be at most 500 characters")
	}
	if category != nil && *category != "" {
		v.check(menu.ValidCategory(*category), "category", "must be one of "+strings.Join(menu.Categories, ", "))
	}
	if price != nil && *price != 0 {
		v.check(*price >= minPriceSantim && *price <= maxPriceSantim, "price_santim", "must be between 100 and 10000000")
	}
	if price != nil && *price == 0 {
		v.check(false, "price_santim", "must be between 100 and 10000000")
	}
}
