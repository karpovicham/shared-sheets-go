// Package auth manages Google consent and refresh for one approved Mac session.
// The connector serializes access, including browser callbacks.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/google"
	"shared-sheets-go/internal/sheets"
)

type Session struct {
	policy  config.OAuth
	timing  config.AuthTiming
	http    *http.Client
	folder  string
	cfg     credentials.Data
	save    func(credentials.Data) error
	pending selection
	client  *sheets.Client
	expires time.Time
}

type selection struct {
	ticket, refresh string
	deadline        time.Time
}

// Selection is the only credential response sent to Google Picker.
type Selection struct {
	Ticket      string `json:"ticket"`
	AccessToken string `json:"accessToken"`
}

type Status struct {
	Connected        bool   `json:"connected"`
	Reason           string `json:"reason,omitempty"`
	AutomaticRefresh bool   `json:"automaticRefresh,omitempty"`
	ExpiresAt        string `json:"expiresAt,omitempty"`
}

func New(client *http.Client, folder string, cfg credentials.Data, save func(credentials.Data) error, timing config.AuthTiming, policy config.OAuth) *Session {
	return &Session{policy: policy, timing: timing, http: client, folder: folder, cfg: cfg, save: save}
}

func (s *Session) ClientID() string { return s.cfg.ClientID }

func (s *Session) CancelSelection() { s.pending = selection{} }

func Nonce() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func (s *Session) store(next credentials.Data) error {
	if err := s.save(next); err != nil {
		return err
	}
	s.cfg = next
	return nil
}

func (s *Session) Disconnect() error {
	s.client = nil
	s.CancelSelection()
	return s.store(credentials.Data{ClientID: s.cfg.ClientID, Secret: s.cfg.Secret})
}

func (s *Session) oauth() *oauth2.Config {
	return &oauth2.Config{
		ClientID: s.cfg.ClientID, ClientSecret: s.cfg.Secret,
		RedirectURL: s.policy.Origin, Scopes: []string{s.policy.Scope},
		Endpoint: oauth2.Endpoint{TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams},
	}
}

func (s *Session) validate(t *oauth2.Token) error {
	raw := t.Extra("scope")
	scope, _ := raw.(string)
	if t.AccessToken == "" || time.Until(t.Expiry) <= time.Minute || raw != nil && strings.TrimSpace(scope) != s.policy.Scope {
		return errors.New("missing or unexpected Google permission")
	}
	return nil
}

func (s *Session) Begin(ctx context.Context, code string) (*Selection, error) {
	if code == "" {
		return nil, errors.New("missing authorization code")
	}
	s.CancelSelection()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)
	token, err := s.oauth().Exchange(ctx, code)
	if err != nil {
		return nil, google.SafeError(ctx, err)
	}
	if err := s.validate(token); err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, errors.New("missing Google refresh token, renew consent")
	}
	ttl := min(s.timing.SelectionTTL, time.Until(token.Expiry)-time.Minute)
	s.pending = selection{Nonce(), token.RefreshToken, time.Now().Add(ttl)}
	return &Selection{Ticket: s.pending.ticket, AccessToken: token.AccessToken}, nil
}

func (s *Session) SelectFile(ctx context.Context, ticket, id string) error {
	if ticket == "" || ticket != s.pending.ticket || !time.Now().Before(s.pending.deadline) {
		return errors.New("expired selection. Sign in again")
	}
	if err := s.refresh(ctx, s.pending.refresh, id, true); err != nil {
		return err
	}
	s.CancelSelection()
	return nil
}

func (s *Session) refresh(ctx context.Context, refresh, id string, selecting bool) error {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.http)
	source := s.oauth().TokenSource(ctx, &oauth2.Token{RefreshToken: refresh})
	token, err := source.Token()
	if err != nil {
		var grant *oauth2.RetrieveError
		if errors.As(err, &grant) && grant.ErrorCode == "invalid_grant" {
			if s.cfg.Refresh == refresh {
				if err := s.Disconnect(); err != nil {
					return err
				}
			}
			return errors.New("authorization expired for Google, use connect again")
		}
		return google.SafeError(ctx, err)
	}
	if err := s.validate(token); err != nil {
		return err
	}
	client, err := sheets.New(ctx, s.http, s.folder, id, token.AccessToken)
	if err != nil {
		return err
	}
	if _, err := client.Check(ctx); err != nil {
		return err
	}
	// Persist only after the new token and the file's direct parent are verified.
	if selecting || token.RefreshToken != s.cfg.Refresh {
		cfg := s.cfg
		cfg.IDs = []string{id}
		cfg.Refresh = token.RefreshToken
		if err := s.store(cfg); err != nil {
			return err
		}
	}
	s.client = client
	s.expires = time.Now().Add(min(time.Hour, time.Until(token.Expiry)))
	return nil
}

func (s *Session) ensure(ctx context.Context) error {
	if s.client != nil && time.Until(s.expires) > s.timing.RefreshAhead {
		return nil
	}
	s.client = nil
	if s.cfg.Refresh == "" || len(s.cfg.IDs) != 1 {
		return errors.New("use connect to select a spreadsheet")
	}
	return s.refresh(ctx, s.cfg.Refresh, s.cfg.IDs[0], false)
}

func (s *Session) Status(ctx context.Context) Status {
	if err := s.ensure(ctx); err != nil {
		return Status{Reason: err.Error()}
	}
	return Status{Connected: true, AutomaticRefresh: true, ExpiresAt: s.expires.UTC().Format(time.RFC3339)}
}

// WithClient refreshes near expiry and retries once only on HTTP 401.
func (s *Session) WithClient(ctx context.Context, fn func(*sheets.Client) (any, error)) (any, error) {
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	result, err := fn(s.client)
	if !errors.Is(err, google.ErrUnauthorized) {
		return result, err
	}
	s.client = nil
	if err := s.ensure(ctx); err != nil {
		return nil, err
	}
	return fn(s.client)
}
