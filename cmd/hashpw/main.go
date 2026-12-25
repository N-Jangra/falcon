// Command hashpw prints the bcrypt hash of a password read from standard input.
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/njangra/falcon-tunnel/internal/auth"
)

func main() {
	fmt.Fprint(os.Stderr, "Password (shown as you type): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	password := strings.TrimRight(line, "\r\n")
	if password == "" {
		log.Fatalf("no password given: %v", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		log.Fatalf("hash password: %v", err)
	}
	fmt.Println(hash)
}
