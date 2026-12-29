package keychain

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
)

const HelperCommand = "keychain-helper"

func init() {
	// AppKit must run on the startup thread. Leave the MCP process unpinned.
	if len(os.Args) > 1 && os.Args[1] == HelperCommand {
		runtime.LockOSThread()
	}
}

// RunHelper uses descriptor 3 for replies. Never log credential decoding errors.
func RunHelper(args []string) error {
	if len(args) == 1 && args[0] == "check-approval" {
		return approve(30*time.Second, "Shared Sheets approval test — no Keychain data will be read")
	}
	return run(args, service, "Unlock the Shared Sheets Go connector for this local session")
}

func run(args []string, serviceName, reason string) error {
	invalid := errors.New("invalid helper arguments")
	if len(args) != 2 && len(args) != 3 {
		return invalid
	}
	mode := credentials.Mode(args[0])
	if mode != credentials.Unlock && mode != credentials.Initialize && mode != credentials.Configure {
		return invalid
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(args[1]) || args[1] == "root" {
		return invalid
	}
	timeout := config.MaxApproval
	if len(args) == 3 {
		ns, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil || ns <= 0 || ns > int64(config.MaxApproval) {
			return invalid
		}
		timeout = time.Duration(ns)
	}
	pipe := os.NewFile(3, "credential responses")
	if pipe == nil {
		return errors.New("missing response pipe")
	}
	defer func() { _ = pipe.Close() }()
	if info, err := pipe.Stat(); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("invalid response pipe")
	}
	if err := approve(timeout, reason); err != nil {
		return err
	}
	return serve(mode, item{service: serviceName, account: args[1]}, prompt, os.Stdin, pipe)
}

type store interface {
	read() (credentials.Data, bool, error)
	save(credentials.Data) error
}

func serve(mode credentials.Mode, items store, ask func() (credentials.Data, error), in io.Reader, out io.Writer) error {
	var cfg credentials.Data
	var err error
	var found bool
	if mode != credentials.Configure {
		cfg, found, err = items.read()
		if err != nil {
			return err
		}
	}
	if !found {
		if mode == credentials.Unlock {
			return errors.New("missing item")
		}
		cfg, err = ask()
		if err != nil {
			return err
		}
	}
	if cfg.ClientID == "" || cfg.Secret == "" {
		return errors.New("invalid credentials")
	}
	enc := json.NewEncoder(out)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		var next credentials.Data
		if json.Unmarshal(scanner.Bytes(), &next) != nil || next.ClientID != cfg.ClientID || next.Secret != cfg.Secret {
			return errors.New("invalid credential update")
		}
		if err := items.save(next); err != nil {
			return err
		}
		if err := enc.Encode(true); err != nil {
			return err
		}
	}
	return scanner.Err()
}

var webID = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9_-]+[.]apps[.]googleusercontent[.]com$`)

func validationMessage(cfg credentials.Data) string {
	if !webID.MatchString(cfg.ClientID) {
		return "Enter the complete web application client ID ending in .apps.googleusercontent.com."
	}
	if !strings.HasPrefix(cfg.Secret, "GOCSPX-") || len(cfg.Secret) < 16 || strings.ContainsAny(cfg.Secret, "•…*") || strings.HasSuffix(cfg.Secret, "googleusercontent.com") {
		return "Enter the full OAuth client secret from Apple Passwords, not an API key, masked value, or password."
	}
	return ""
}
