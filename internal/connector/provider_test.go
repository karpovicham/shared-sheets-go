package connector

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/google"
	"shared-sheets-go/internal/sheets"
)

type fakeProvider struct {
	data             credentials.Data
	modes            []credentials.Mode
	folder           string
	openErr, saveErr error
	closes, saves    int
}

func (p *fakeProvider) Open(_ context.Context, folder string, mode credentials.Mode) (credentials.Store, credentials.Data, error) {
	p.modes = append(p.modes, mode)
	p.folder = folder
	if p.openErr != nil {
		return nil, credentials.Data{}, p.openErr
	}
	return p, p.data, nil
}

func (p *fakeProvider) Save(data credentials.Data) error {
	p.saves++
	if p.saveErr != nil {
		return p.saveErr
	}
	p.data = data
	return nil
}

func (p *fakeProvider) Close() error { p.closes++; return nil }

func TestOneApprovalPerSession(t *testing.T) {
	provider := &fakeProvider{data: credentials.Data{ClientID: "example", Secret: "dummy", Refresh: "old", IDs: []string{"demo"}}}
	app := New(t.Context(), config.DefaultConfig("folder"), provider)
	f := mock(t)
	app.http = google.NewClient(f, app.timing.GoogleRequest)
	if len(provider.modes) != 0 {
		t.Fatal("eager credential access")
	}
	for session := 1; session <= 2; session++ {
		for request := range 3 {
			if err := app.unlock(); err != nil {
				t.Fatal(err)
			}
			// Force a refresh and retry while the same store is still open.
			f.expired = request == 1
			_, err := app.session.WithClient(t.Context(), func(client *sheets.Client) (any, error) {
				return client.ReadCells(t.Context(), sheets.ReadRequest{ID: "demo", Tab: "Data", Range: "A1"})
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(provider.modes) != session || provider.modes[session-1] != credentials.Unlock || provider.folder != "folder" {
			t.Fatal("unexpected credential opens", provider.modes)
		}
		if f.refreshes != session*2 || provider.data.Refresh != "saved" {
			t.Fatal("refresh did not use the active store")
		}
		if err := app.lock(); err != nil {
			t.Fatal(err)
		}
		if provider.closes != session || app.session != nil || app.vault != nil {
			t.Fatal("session survived lock")
		}
	}
	if err := app.Close(); err != nil || provider.closes != 2 {
		t.Fatal("duplicate close", err)
	}
}

func TestProviderFailureLeavesSessionLocked(t *testing.T) {
	denied := errors.New("approval denied")
	p := &fakeProvider{openErr: denied}
	c := New(t.Context(), config.DefaultConfig("folder"), p)
	defer func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}()
	if !errors.Is(c.unlock(), denied) || c.session != nil || c.vault != nil {
		t.Fatal("approval failure was ignored")
	}
	p.openErr = nil
	p.saveErr = errors.New("cannot save")
	if !errors.Is(c.open(credentials.Initialize), p.saveErr) || p.closes != 1 || c.session != nil || c.vault != nil {
		t.Fatal("failed initialization left a store open")
	}
}

func TestDisconnectLocksAfterSaveFailure(t *testing.T) {
	provider := &fakeProvider{
		data:    credentials.Data{ClientID: "example", Secret: "dummy", Refresh: "saved", IDs: []string{"demo"}},
		saveErr: errors.New("cannot update Keychain"),
	}
	c := New(t.Context(), config.DefaultConfig("folder"), provider)
	if err := c.unlock(); err != nil {
		t.Fatal(err)
	}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "disconnect"}}
	res, _, err := c.sessionTool(t.Context(), req, struct{}{})
	if err != nil || !res.IsError || provider.saves != 1 {
		t.Fatal("disconnect must report the failed Keychain update")
	}
	if c.session != nil || c.vault != nil || provider.closes != 1 {
		t.Fatal("disconnect left the session unlocked")
	}
	if err := c.unlock(); err != nil || len(provider.modes) != 2 {
		t.Fatal("next use must require fresh approval")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}
