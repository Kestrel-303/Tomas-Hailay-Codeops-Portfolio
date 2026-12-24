package main

func load(getenv func(string) string) string { return getenv("SECRET_TOKEN") }
