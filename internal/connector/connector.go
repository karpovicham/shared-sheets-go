// Package connector binds MCP tools and the temporary Picker to one Mac session.
package connector

import (
	"context"
	"errors"
	"net/http"
	"time"

	"shared-sheets-go/internal/auth"
	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/google"
)

// Connector serializes session operations, including selection, writes and lock.
// The permit lets cancelled callers stop waiting without acquiring a mutex.
type Connector struct {
	lifetime context.Context
	cancel   context.CancelFunc
	permit   chan struct{}
	timing   config.Timeouts
	folder   string
	oauth    config.OAuth
	http     *http.Client
	session  *auth.Session
	provider credentials.Provider
	vault    credentials.Store
	picker   *picker
}

func New(ctx context.Context, settings config.Config, provider credentials.Provider) *Connector {
	lifetime, cancel := context.WithCancel(ctx)
	return &Connector{
		provider: provider,
		lifetime: lifetime, cancel: cancel,
		permit: make(chan struct{}, 1),
		folder: settings.Folder,
		timing: settings.Timing,
		oauth:  settings.OAuth,
		http:   google.NewClientWithRetry(nil, settings.Timing.GoogleRequest, settings.Retry),
	}
}

func (c *Connector) acquire(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.lifetime.Done():
		return c.lifetime.Err()
	case c.permit <- struct{}{}:
		if err := errors.Join(c.lifetime.Err(), ctx.Err()); err != nil {
			c.release()
			return err
		}
		return nil
	}
}

func (c *Connector) release() { <-c.permit }

func (c *Connector) unlock() error {
	if c.session != nil {
		return nil
	}
	return c.open(credentials.Unlock)
}

func (c *Connector) open(mode credentials.Mode) error {
	vault, cfg, err := c.provider.Open(c.lifetime, c.folder, mode)
	if err != nil {
		return err
	}
	if mode == credentials.Initialize && cfg.Refresh == "" {
		if err := vault.Save(cfg); err != nil {
			return errors.Join(err, vault.Close())
		}
	}
	c.vault = vault
	c.session = auth.New(c.http, c.folder, cfg, vault.Save, c.timing.Auth, c.oauth)
	return nil
}

func (c *Connector) lock() error {
	c.session = nil
	err := c.stopPicker()
	if c.vault != nil {
		err = errors.Join(err, c.vault.Close())
		c.vault = nil
	}
	return err
}

func (c *Connector) Close() error {
	c.cancel()
	defer c.http.CloseIdleConnections()
	select {
	case c.permit <- struct{}{}:
		p := c.picker
		err := c.lock()
		c.release()
		if p != nil {
			ctx, cancel := context.WithTimeout(context.Background(), c.timing.PickerShutdown)
			defer cancel()
			if shutdownErr := p.server.Shutdown(ctx); shutdownErr != nil {
				_ = p.server.Close()
				return errors.Join(err, shutdownErr)
			}
		}
		return err
	case <-time.After(c.timing.ShutdownWait):
		return errors.New("timed out waiting for connector shutdown")
	}
}

// Cancel requests on either MCP cancellation or process shutdown.
func (c *Connector) startCall(ctx context.Context) (context.Context, func(), error) {
	if err := c.acquire(ctx); err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.lifetime, cancel)
	return ctx, func() {
		stop()
		cancel()
		c.release()
	}, nil
}
