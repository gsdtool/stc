// Package web is the small HTTP layer of shop: a router that remembers its routes, and a JSON
// response.
package web

import (
	"encoding/json"
	"net/http"
)

// Router registers handlers on Mux and keeps their patterns in order.
type Router struct {
	Mux      *http.ServeMux
	Patterns []string
}

// Handle registers handler for pattern.
func (router *Router) Handle(pattern string, handler http.HandlerFunc) {
	router.Mux.HandleFunc(pattern, handler)
	router.Patterns = append(router.Patterns, pattern)
}

// JSON writes value as a JSON response.
func JSON(writer http.ResponseWriter, value any) {
	writer.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(writer).Encode(value)
}
