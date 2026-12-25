package main

import (
	"log"
	"os"

	"github.com/njangra/falcon-tunnel/internal/app"
)

// Command hashpw prints the bcrypt hash of a password read from standard input.
func main() {
	if err := app.HashPassword(os.Stdin, os.Stdout, os.Stderr); err != nil {
		log.Fatal(err)
	}
}
