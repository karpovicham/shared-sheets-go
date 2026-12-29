// Package app configures and runs the connector or its setup commands.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/connector"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/keychain"
)

func Run(ctx context.Context, args []string) error {
	mode := ""
	if len(args) > 0 {
		mode = args[0]
		if len(args) != 1 || (mode != "init" && mode != "--configure") {
			return errors.New("usage: shared-sheets-go [init | --configure]")
		}
	}
	path, err := config.Path()
	if err != nil {
		return err
	}
	if mode == "init" {
		if err := initConfig(ctx, path, os.Stdin, os.Stderr); err != nil {
			return err
		}
	}
	settings, err := config.Load(path)
	if err != nil {
		return err
	}
	provider := keychain.Provider{Timing: settings.Timing.Keychain}
	if mode == "--configure" {
		vault, cfg, err := provider.Open(ctx, settings.Folder, credentials.Configure)
		if err != nil {
			return err
		}
		return errors.Join(vault.Save(cfg), vault.Close())
	}
	app := connector.New(ctx, settings, provider)
	if mode == "init" {
		if _, ok := os.LookupEnv(config.FolderEnv); ok {
			fmt.Fprintln(os.Stderr, "Using the GOOGLE_DRIVE_FOLDER_ID override for this session.")
		}
		fmt.Fprintln(os.Stderr, "Approve the Mac prompt. Enter OAuth credentials only in the Keychain dialog.")
		err = app.Initialize(ctx, os.Stderr)
		return errors.Join(err, app.Close())
	}
	server, err := app.Server()
	if err != nil {
		return err
	}
	err = server.Run(ctx, &mcp.StdioTransport{MaxLineLength: 16 << 20})
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	return errors.Join(err, app.Close())
}
