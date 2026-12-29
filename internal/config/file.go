package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"shared-sheets-go/internal/google"
	"shared-sheets-go/internal/sheets"
)

const FolderEnv = "GOOGLE_DRIVE_FOLDER_ID"

type Config struct {
	Folder string
	Timing Timeouts
	OAuth  OAuth
	Retry  google.RetryPolicy
}

func Path() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "shared-sheets", "config.yaml"), nil
}

// Only non-secret values belong here. Strings let us use the same duration
// parser and limits for both YAML and explicit environment overrides.
type document map[string]map[string]string

func read(path string) (document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc document
	if dec.Decode(&doc) != nil || len(doc) == 0 || !errors.Is(dec.Decode(new(yaml.Node)), io.EOF) {
		return nil, errors.New("expected a single YAML mapping in config.yaml")
	}
	return doc, nil
}

func Load(path string) (Config, error) {
	doc, err := read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	return resolve(doc, os.LookupEnv)
}

func (d document) value(section, key, env, fallback string, lookup func(string) (string, bool)) string {
	if v, ok := lookup(env); ok {
		return v
	}
	if v, ok := d[section][key]; ok {
		return v
	}
	return fallback
}

func DefaultConfig(folder string) Config {
	oauth, _ := parseOAuth(DefaultOrigin, "drive.file")
	return Config{Folder: folder, Timing: Defaults(), OAuth: oauth, Retry: google.DefaultRetry()}
}

func resolve(doc document, lookup func(string) (string, bool)) (Config, error) {
	t := Defaults()
	allowed := map[string]bool{"google.folder_id": true, "auth.origin": true, "auth.scope": true, "google.read_retries": true, "google.max_retry_after": true}
	for _, setting := range t.settings() {
		allowed[setting.section+"."+setting.field] = true
	}
	for section, fields := range doc {
		if len(fields) == 0 {
			return Config{}, fmt.Errorf("empty configuration section %q", section)
		}
		for field := range fields {
			if !allowed[section+"."+field] {
				return Config{}, fmt.Errorf("unknown config.yaml setting %q", section+"."+field)
			}
		}
	}
	folder := doc.value("google", "folder_id", FolderEnv, "", lookup)
	if !sheets.ValidFolder(folder) {
		return Config{}, errors.New("run shared-sheets-go init or set GOOGLE_DRIVE_FOLDER_ID to a single folder ID")
	}
	timing, err := loadTiming(doc, lookup)
	if err != nil {
		return Config{}, err
	}
	cfg := DefaultConfig(folder)
	cfg.Timing = timing
	origin := doc.value("auth", "origin", "SHARED_SHEETS_ORIGIN", cfg.OAuth.Origin, lookup)
	scope := doc.value("auth", "scope", "SHARED_SHEETS_SCOPE", cfg.OAuth.Scope, lookup)
	cfg.OAuth, err = parseOAuth(origin, scope)
	if err != nil {
		return Config{}, err
	}
	count := doc.value("google", "read_retries", "SHARED_SHEETS_READ_RETRIES", strconv.Itoa(cfg.Retry.Count), lookup)
	delay := doc.value("google", "max_retry_after", "SHARED_SHEETS_MAX_RETRY_AFTER", cfg.Retry.MaxRetryAfter.String(), lookup)
	cfg.Retry.Count, err = strconv.Atoi(count)
	if err != nil || cfg.Retry.Count < 0 || cfg.Retry.Count > 2 {
		return Config{}, errors.New("google.read_retries must be 0, 1 or 2")
	}
	cfg.Retry.MaxRetryAfter, err = time.ParseDuration(delay)
	if err != nil || cfg.Retry.MaxRetryAfter <= 0 || cfg.Retry.MaxRetryAfter > 4*time.Second {
		return Config{}, errors.New("google.max_retry_after must be positive and at most 4s")
	}
	return cfg, nil
}

// Create never replaces a user's existing configuration. Environment overrides
// affect the process only, so they cannot accidentally become saved defaults.
func Create(path, folder string) error {
	if !sheets.ValidFolder(folder) {
		return errors.New("invalid folder ID")
	}
	cfg := DefaultConfig(folder)
	doc := document{
		"google": {"folder_id": folder, "read_retries": strconv.Itoa(cfg.Retry.Count), "max_retry_after": cfg.Retry.MaxRetryAfter.String()},
		"auth":   {"origin": cfg.OAuth.Origin, "scope": cfg.OAuth.Scope},
	}
	t := Defaults()
	for _, s := range t.settings() {
		if doc[s.section] == nil {
			doc[s.section] = map[string]string{}
		}
		doc[s.section][s.field] = s.dest.String()
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	if err = errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Link(tmp.Name(), path)
}
