package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"shared-sheets-go/internal/keychain"
)

// Exercise the real entry point and self-exec path. Only this test binary
// replaces the native dialog with a fake reply on the credential pipe.
func TestMain(m *testing.M) {
	if marker := os.Getenv("SHARED_SHEETS_TEST_MARKER"); marker != "" && len(os.Args) == 1 {
		main()
		os.Exit(0)
	} else if marker != "" && len(os.Args) == 4 && os.Args[1] == keychain.HelperCommand && os.Args[2] == "unlock" && os.Args[3] == "demo" {
		out := os.NewFile(3, "reply")
		if _, err := fmt.Fprintln(out, `{"client_id":"test","client_secret":"dummy"}`); err != nil {
			os.Exit(1)
		}
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			os.Exit(1)
		}
		if os.WriteFile(marker, nil, 0600) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestShutdown(t *testing.T) {
	dir := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		signal os.Signal
	}{{"stdin", nil}, {"SIGINT", os.Interrupt}, {"SIGTERM", syscall.SIGTERM}} {
		t.Run(test.name, func(t *testing.T) {
			marker := filepath.Join(dir, test.name)
			cmd := exec.CommandContext(t.Context(), binary)
			cmd.Env = []string{"HOME=" + dir, "SHARED_SHEETS_TEST_MARKER=" + marker, "GOOGLE_DRIVE_FOLDER_ID=demo"}
			input, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			output, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill() }()
			timer := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
			defer timer.Stop()
			reader := bufio.NewReader(output)
			request := func(msg string) string {
				t.Helper()
				if _, err := fmt.Fprintln(input, msg); err != nil {
					t.Fatal(err)
				}
				line, err := reader.ReadString('\n')
				if err != nil || !json.Valid([]byte(line)) {
					t.Fatalf("invalid server reply %q: %v", line, err)
				}
				return line
			}
			request(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"offline","version":"1"}}}`)
			if _, err := fmt.Fprintln(input, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); err != nil {
				t.Fatal(err)
			}
			line := request(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"session_status","arguments":{}}}`)
			if !strings.Contains(line, "connected") {
				t.Fatalf("unexpected status %s", line)
			}
			if test.signal == nil {
				if err := input.Close(); err != nil {
					t.Fatal(err)
				}
			} else if err := cmd.Process.Signal(test.signal); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("shutdown: %v %s", err, stderr.String())
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("helper did not exit on EOF")
			}
		})
	}
}
