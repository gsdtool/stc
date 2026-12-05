// Command shop is the larger example project of stc: an HTTP service whose modules, entities and
// routes are added by the recipes in .stc/recipes/. `go run . routes` lists the routes; without an
// argument it serves them on :8080.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"example.com/shop/internal/web"
	// stc:imports
)

func main() {
	router := &web.Router{Mux: http.NewServeMux()}
	// stc:mounts

	if len(os.Args) == 2 && os.Args[1] == "routes" {
		for _, pattern := range router.Patterns {
			fmt.Println(pattern)
		}
		return
	}
	log.Fatal(http.ListenAndServe(":8080", router.Mux))
}
