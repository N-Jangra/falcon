package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/njangra/falcon-tunnel/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A second interrupt ends the program at once.
	context.AfterFunc(ctx, stop)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)

	// The variable keeps the password out of the process list and the config file.
	if err := app.Client(ctx, os.Args[1:], os.Getenv("FALCON_PASSWORD"), hup); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatalf("client: %v", err)
	}
}
