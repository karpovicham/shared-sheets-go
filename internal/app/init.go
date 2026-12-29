package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/sheets"
)

func folderID(input string) (string, error) {
	id := strings.TrimSpace(input)
	if u, err := url.Parse(id); err == nil && u.Scheme == "https" && u.Host == "drive.google.com" && u.User == nil {
		prefix, tail, ok := strings.Cut(strings.TrimSuffix(u.Path, "/"), "/folders/")
		if ok && (prefix == "/drive" || strings.HasPrefix(prefix, "/drive/u/")) {
			id = tail
		}
	}
	if !sheets.ValidFolder(id) {
		return "", errors.New("enter only the Drive folder URL or folder ID")
	}
	return id, nil
}

func initConfig(ctx context.Context, path string, in io.Reader, out io.Writer) error {
	if _, err := os.Stat(path); err == nil {
		_, err := fmt.Fprintln(out, "Using existing configuration at", path)
		return err
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := fmt.Fprint(out, "Drive folder URL or ID: "); err != nil {
		return err
	}
	scanner := bufio.NewScanner(in)
	ready := make(chan bool, 1)
	go func() { ready <- scanner.Scan() }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ok := <-ready:
		if !ok {
			return errors.New("no folder supplied")
		}
	}
	id, err := folderID(scanner.Text())
	if err != nil {
		return err
	}
	if override, ok := os.LookupEnv(config.FolderEnv); ok && override != id {
		return errors.New("GOOGLE_DRIVE_FOLDER_ID conflicts with the entered folder, unset it and retry")
	}
	if err := config.Create(path, id); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Created", path)
	return err
}
