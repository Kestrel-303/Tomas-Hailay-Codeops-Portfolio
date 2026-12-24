package auth

import "addiseats/day57to63/internal/user"

// Action is something a route lets a caller do.
type Action string

const (
	ActDishCreate  Action = "dish:create"
	ActDishUpdate  Action = "dish:update"
	ActOrderCreate Action = "order:create"
	ActOrderRead   Action = "order:read"
	ActOrderUpdate Action = "order:update"
	ActProfileRead Action = "profile:read"
)

// Matrix is the role permission matrix. It answers "may this role ever
// do this?". Whether the caller may touch a particular dish or order is
// an ownership question the handler answers afterwards.
var Matrix = map[Action][]user.Role{
	ActDishCreate:  {user.Restaurant, user.Admin},
	ActDishUpdate:  {user.Restaurant, user.Admin},
	ActOrderCreate: {user.Customer},
	ActOrderRead:   {user.Customer, user.Restaurant, user.Courier, user.Admin},
	ActOrderUpdate: {user.Customer, user.Restaurant, user.Courier, user.Admin},
	ActProfileRead: {user.Customer, user.Restaurant, user.Courier, user.Admin},
}

// Can reports whether role may perform action. Unknown actions are denied.
func Can(role user.Role, action Action) bool {
	for _, r := range Matrix[action] {
		if r == role {
			return true
		}
	}
	return false
}
