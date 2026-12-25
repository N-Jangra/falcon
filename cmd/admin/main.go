package main

import (
	"log"
	"os"

	"github.com/njangra/falcon-tunnel/internal/app"
)

// Command admin lists and closes connections and reloads settings.
func main() {
	if err := app.Admin(os.Args[1:], os.Getenv("FALCON_ADMIN_PASSWORD"), os.Stdout); err != nil {
		log.Fatal(err)
	}
}
