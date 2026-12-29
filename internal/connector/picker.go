package connector

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"shared-sheets-go/internal/auth"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/sheets"
)

//go:embed authorize.html
var page string

type picker struct {
	server    *http.Server
	listener  net.Listener
	path      string
	deadline  time.Time
	done      chan error
	connected chan struct{}
}

func (c *Connector) connect(ctx context.Context) (string, error) {
	if c.session.Status(ctx).Connected {
		return "Already connected. Use list_sheets to see the selected spreadsheet.", nil
	}
	if c.picker == nil {
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp", c.oauth.Address)
		if err != nil {
			return "", fmt.Errorf("cannot listen on %s: %w", c.oauth.Address, err)
		}
		p := &picker{listener: ln, done: make(chan error, 1), connected: make(chan struct{})}
		p.server = &http.Server{
			Handler:     http.HandlerFunc(c.handlePicker),
			BaseContext: func(net.Listener) context.Context { return c.lifetime },
			ReadTimeout: c.timing.PickerRead, WriteTimeout: c.timing.PickerWrite,
		}
		p.server.SetKeepAlivesEnabled(false)
		c.picker = p
		go func() { p.done <- p.server.Serve(ln) }()
	}
	p := c.picker
	if p.path == "" || !time.Now().Before(p.deadline) {
		c.session.CancelSelection()
		p.path = "/" + auth.Nonce()
		p.deadline = time.Now().Add(c.timing.SignInTTL)
	}
	return "Open " + c.oauth.Origin + p.path + " to sign in and choose a Google Sheet.", nil
}

// Stop accepting new connections. The current callback must finish writing
// before its connection closes, so never call Shutdown inside that handler.
func (c *Connector) stopPicker() error {
	p := c.picker
	c.picker = nil
	if p == nil || p.listener == nil {
		return nil
	}
	closeErr := p.listener.Close()
	if errors.Is(closeErr, net.ErrClosed) {
		closeErr = nil
	}
	err := <-p.done
	if errors.Is(err, net.ErrClosed) || errors.Is(err, http.ErrServerClosed) {
		return closeErr
	}
	return errors.Join(closeErr, err)
}

func (c *Connector) handlePicker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin")
	if "http://"+r.Host != c.oauth.Origin {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var input struct{ Action, Code, Ticket, ID string }
	if r.Method != http.MethodGet {
		if r.Method != http.MethodPost || r.Header.Get("Origin") != c.oauth.Origin ||
			r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Requested-With") != "XmlHttpRequest" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16000))
		if err != nil || json.Unmarshal(body, &input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	ctx := r.Context()
	if c.acquire(ctx) != nil {
		w.WriteHeader(http.StatusGone)
		return
	}
	defer c.release()
	p := c.picker
	if p == nil || p.path == "" || p.path != r.RequestURI || !time.Now().Before(p.deadline) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodGet {
		cfg, _ := json.Marshal(map[string]string{"clientId": c.session.ClientID(), "folder": c.folder, "mime": sheets.MIME, "scope": c.oauth.Scope})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, strings.Replace(page, "/*CONFIG*/", string(cfg), 1))
		return
	}
	var output any
	var err error
	switch input.Action {
	case "begin":
		output, err = c.session.Begin(ctx, input.Code)
	case "select":
		err = c.session.SelectFile(ctx, input.Ticket, input.ID)
		if err == nil {
			err = c.stopPicker()
			if err == nil && p.connected != nil {
				defer close(p.connected)
			}
			output = map[string]bool{"connected": true}
		}
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(output)
}

// Initialize uses the same approval, OAuth and file-selection flow as connect.
// Release the session permit before waiting for the browser to call back.
func (c *Connector) Initialize(ctx context.Context, out io.Writer) error {
	if err := c.acquire(ctx); err != nil {
		return err
	}
	if err := c.open(credentials.Initialize); err != nil {
		c.release()
		return err
	}
	message, err := c.connect(ctx)
	p := c.picker
	c.release()
	if err != nil {
		return err
	}
	if p == nil {
		_, err := fmt.Fprintln(out, "Saved authorization verified. Your spreadsheet is connected.")
		return err
	}
	if _, err := fmt.Fprintln(out, message); err != nil {
		return err
	}
	timer := time.NewTimer(time.Until(p.deadline))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("sign-in link expired, run init again")
	case <-p.connected:
		_, err := fmt.Fprintln(out, "Connected. Google authorization is saved in Keychain.")
		return err
	}
}
