package main

func load(getenv func(string) string) (string, string) {
	origin := getenv("CORS_ALLOWED_ORIGINS")
	if origin == "" {
		origin = "http://localhost:3000"
	}
	return getenv("PORT"), origin
}
