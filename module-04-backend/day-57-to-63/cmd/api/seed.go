package main

import (
	"addiseats/day57to63/internal/menu"
	"addiseats/day57to63/internal/user"
)

// demoPassword is shared by every demo account. Seeding is refused in
// production, so this never protects anything real.
const demoPassword = "DemoPass!2026"

type demoAccount struct {
	Email        string
	Name         string
	Role         user.Role
	RestaurantID string
}

var demoAccounts = []demoAccount{
	{"almaz@addiseats.test", "Almaz Tesfaye", user.Customer, ""},
	{"bereket@addiseats.test", "Bereket Alemu", user.Customer, ""},
	{"kitchen@kategna.test", "Kategna Kitchen", user.Restaurant, "rst_kategna"},
	{"kitchen@yod.test", "Yod Abyssinia Kitchen", user.Restaurant, "rst_yod"},
	{"rider@addiseats.test", "Samuel Rider", user.Courier, ""},
	{"ops@addiseats.test", "Ops Admin", user.Admin, ""},
}

var demoDishes = []menu.Dish{
	{RestaurantID: "rst_kategna", Name: "Kitfo", Description: "Minced beef with mitmita and niter kibbeh", Category: "mains", PriceSantim: 42000, Available: true},
	{RestaurantID: "rst_kategna", Name: "Sambusa", Description: "Three lentil sambusas", Category: "starters", PriceSantim: 9000, Available: true},
	{RestaurantID: "rst_kategna", Name: "Ayib", Description: "Fresh cottage cheese", Category: "sides", PriceSantim: 6000, Available: true},
	{RestaurantID: "rst_yod", Name: "Derek Tibs", Description: "Pan-fried beef with rosemary", Category: "mains", PriceSantim: 32000, Available: true},
	{RestaurantID: "rst_yod", Name: "Shiro Wot", Description: "Chickpea stew", Category: "mains", PriceSantim: 18000, Available: true},
	{RestaurantID: "rst_yod", Name: "Buna", Description: "Ethiopian coffee", Category: "drinks", PriceSantim: 4500, Available: true},
	{RestaurantID: "rst_yod", Name: "Tej", Description: "Honey wine", Category: "drinks", PriceSantim: 12000, Available: false},
}

func (a *app) seedDemo() error {
	for _, acc := range demoAccounts {
		hash, err := a.hasher.Hash(demoPassword)
		if err != nil {
			return err
		}
		if _, err := a.users.Create(user.User{Email: acc.Email, Name: acc.Name, Role: acc.Role, RestaurantID: acc.RestaurantID, PasswordHash: hash}); err != nil {
			return err
		}
	}
	for _, d := range demoDishes {
		if _, err := a.menu.Create(d); err != nil {
			return err
		}
	}
	return nil
}
