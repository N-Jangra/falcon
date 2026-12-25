package main

import (
	"log"
	"os"

	"github.com/njangra/falcon-tunnel/internal/app"
)

// Command tlsgen makes a self-signed certificate.
func main() {
	if err := app.Certificate(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}
