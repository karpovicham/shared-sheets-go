package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"shared-sheets-go/internal/app"
	"shared-sheets-go/internal/keychain"
)

func main() {
	args := os.Args[1:]
	// Dispatch before loading user settings or starting the MCP transport.
	if len(args) > 0 && args[0] == keychain.HelperCommand {
		if err := keychain.RunHelper(args[1:]); err != nil {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, args)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
