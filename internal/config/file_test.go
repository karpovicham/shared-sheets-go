package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func noEnv(string) (string, bool) { return "", false }

func TestCreatePrivateAndPreserve(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app", "config.yaml")
	t.Setenv("SHARED_SHEETS_GOOGLE_TIMEOUT", "120s")
	if err := Create(path, "abc123"); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, "replacement"); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwrote existing config")
	}
	for name, want := range map[string]os.FileMode{path: 0600, filepath.Dir(path): 0700} {
		info, err := os.Stat(name)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("expected %o on %s", want, name)
		}
	}
	doc, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolve(doc, noEnv)
	if err != nil || got != DefaultConfig("abc123") {
		t.Fatalf("unexpected defaults %+v %v", got, err)
	}
	for _, key := range []string{"client_id", "client_secret", "token", "spreadsheet_id", "api_key"} {
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), key) {
			t.Fatal("unexpected credential field")
		}
	}
	example, err := read("../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(example, noEnv); err == nil {
		t.Fatal("accepted the example folder placeholder")
	}
	example["google"]["folder_id"] = "demo"
	cfg, err := resolve(example, noEnv)
	if err != nil || cfg != DefaultConfig("demo") {
		t.Fatal("example differs from defaults")
	}
}

func TestPrecedence(t *testing.T) {
	doc := document{"google": {"folder_id": "first", "request_timeout": "8s", "read_retries": "0"}, "auth": {"origin": "http://localhost:5000", "refresh_ahead": "3m", "scope": "drive.file"}}
	c, err := resolve(doc, noEnv)
	if err != nil || c.OAuth.Address != "127.0.0.1:5000" || c.Timing.GoogleRequest != 8*time.Second || c.Retry.Count != 0 {
		t.Fatal(c, err)
	}
	env := map[string]string{FolderEnv: "second", "SHARED_SHEETS_GOOGLE_TIMEOUT": "13s", "SHARED_SHEETS_ORIGIN": "http://[::1]:49101", "SHARED_SHEETS_READ_RETRIES": "1", "SHARED_SHEETS_MAX_RETRY_AFTER": "2s"}
	c, err = resolve(doc, func(key string) (string, bool) { v, ok := env[key]; return v, ok })
	if err != nil || c.Folder != "second" || c.OAuth.Address != "[::1]:49101" || c.Timing.GoogleRequest != 13*time.Second || c.Timing.Auth.RefreshAhead != 3*time.Minute || c.Retry.Count != 1 || c.Retry.MaxRetryAfter != 2*time.Second {
		t.Fatal(c, err)
	}
}

func TestRejectUnsafeConfig(t *testing.T) {
	for _, raw := range []string{"", "google: [bad", "google: {folder_id: a, folder_id: b}", "google: {folder_id: demo}\n---\nx: y", "google: {folder_id: demo, client_secret: dummy}", "google: {folder_id: demo, request_timeout: null}", "google: {folder_id: root}", "google: {folder_id: demo, read_retries: 5}", "google: {folder_id: demo, max_retry_after: 5s}", "google: {folder_id: demo}\nauth: {approval_timeout: 3m}"} {
		path := filepath.Join(t.TempDir(), "bad.yaml")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		doc, err := read(path)
		if err == nil {
			_, err = resolve(doc, noEnv)
		}
		if err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, origin := range []string{"http://0.0.0.0:48237", "http://host.test:80", "https://127.0.0.1:443", "http://user@localhost:5000", "http://localhost:5000/", "http://localhost:0", "http://localhost:5000?x", "http://localhost:65536", "http://localhost:5000#frag"} {
		if _, err := parseOAuth(origin, "drive.file"); err == nil {
			t.Errorf("accepted %s", origin)
		}
	}
	t.Setenv(FolderEnv, "demo")
	path := filepath.Join(t.TempDir(), "missing")
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHARED_SHEETS_SCOPE", "https://www.googleapis.com/auth/drive")
	if _, err := Load(path); err == nil {
		t.Fatal("accepted broader scope")
	}
}
