package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shared-sheets-go/internal/auth"
	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/google"
	"shared-sheets-go/internal/sheets"
)

type object = map[string]any

type fake struct {
	always401                  bool
	redirect                   string
	t                          *testing.T
	meta                       object
	move, expired, omitTrashed bool
	write, permission          string
	refreshes                  int
}

func mock(t *testing.T) *fake {
	f := &fake{t: t, permission: config.DefaultConfig("folder").OAuth.Scope, meta: object{"id": "demo", "mimeType": sheets.MIME, "name": "Example", "trashed": false, "parents": []string{"folder"}}}
	return f
}

func (f *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	var text string
	status := 200
	switch {
	case req.URL.Host == "oauth2.googleapis.com":
		if err := req.ParseForm(); err != nil {
			return nil, err
		}
		if req.Form.Get("grant_type") == "authorization_code" {
			f.redirect = req.Form.Get("redirect_uri")
		}
		if req.Form.Get("grant_type") == "refresh_token" {
			f.refreshes++
		}
		text = `{"access_token":"short","refresh_token":"saved","scope":"` + f.permission + `","expires_in":3600}`
	case strings.Contains(req.URL.Path, "/drive/"):
		if f.omitTrashed {
			delete(f.meta, "trashed")
		}
		buf, _ := json.Marshal(f.meta)
		text = string(buf)
	case req.Method != "GET":
		f.write = req.Method
		body, _ := io.ReadAll(req.Body)
		if req.Method == "PUT" {
			if req.URL.Query().Get("valueInputOption") != "RAW" || strings.TrimSpace(string(body)) != `{"values":[["=1+1"]]}` {
				f.t.Error("unsafe literal write")
			}
			text = `{"updatedCells":1}`
		} else {
			if !strings.Contains(strings.ReplaceAll(string(body), `\u0026`, "&"), `edit#gid=7&range=A1`) {
				f.t.Error("unexpected hyperlink")
			}
			text = `{"replies":[{}]}`
		}
	case strings.Contains(req.URL.Path, "/values/"):
		if f.expired || f.always401 {
			f.expired = false
			status = 401
		}
		text = `{"values":[[42]]}`
	default:
		if f.move {
			delete(f.meta, "parents")
		}
		text = `{"sheets":[{"properties":{"sheetId":7,"title":"Data","gridProperties":{"rowCount":10,"columnCount":10}},"data":[{"startRow":1,"startColumn":1,"rowData":[{"values":[{"userEnteredValue":{"stringValue":"old"}}]}]}]}]}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(text))}, nil
}

func TestContract(t *testing.T) {
	data, err := os.ReadFile("cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Case, Name, Error, Write string
		Args                     json.RawMessage
		Meta                     object
		Move                     bool
		Result                   any
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.Case, func(t *testing.T) {
			t.Parallel()
			f := mock(t)
			f.move = test.Move
			for k, v := range test.Meta {
				f.meta[k] = v
			}
			ctx := context.Background()
			a := connected(t, f)
			out, err := call(a, ctx, test.Name, test.Args)
			if f.write != test.Write {
				t.Fatalf("unexpected write %s", f.write)
			}
			if test.Error != "" {
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(test.Error)) {
					t.Fatalf("expected %s, got %v", test.Error, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			buf, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var actual any
			if err := json.Unmarshal(buf, &actual); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, test.Result) {
				t.Fatalf("unexpected result %s", buf)
			}
		})
	}
}

func connected(t *testing.T, f *fake) *Connector {
	t.Helper()
	client := google.NewClient(f, config.Defaults().GoogleRequest)
	saved := credentials.Data{IDs: []string{"demo"}, Refresh: "saved"}
	session := auth.New(client, "folder", saved, func(credentials.Data) error { return nil }, config.Defaults().Auth, config.DefaultConfig("folder").OAuth)
	meta := f.meta
	f.meta = mock(t).meta
	if status := session.Status(context.Background()); !status.Connected {
		t.Fatal(status)
	}
	f.meta = meta
	a := New(t.Context(), config.DefaultConfig("folder"), &fakeProvider{})
	a.session = session
	a.http = client
	return a
}

func TestSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := mock(t)
	var saved credentials.Data
	open := func() *auth.Session {
		return auth.New(google.NewClient(f, config.Defaults().GoogleRequest), "folder", saved, func(cfg credentials.Data) error { saved = cfg; return nil }, config.Defaults().Auth, config.DefaultConfig("folder").OAuth)
	}
	s := open()
	data, err := s.Begin(ctx, "code")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(data)
	if err != nil || bytes.Contains(encoded, []byte("saved")) {
		t.Fatal("refresh token exposed")
	}
	if s.SelectFile(ctx, "wrong", "demo") == nil {
		t.Fatal("invalid ticket accepted")
	}
	delete(f.meta, "parents")
	if s.SelectFile(ctx, data.Ticket, "demo") == nil || saved.Refresh != "" {
		t.Fatal("persisted wrong file")
	}
	f.meta["parents"] = []string{"folder"}
	if err = s.SelectFile(ctx, data.Ticket, "demo"); err != nil {
		t.Fatal(err)
	}
	if s.SelectFile(ctx, data.Ticket, "demo") == nil {
		t.Fatal("replayed ticket accepted")
	}
	next := open()
	f.expired = true
	a := New(t.Context(), config.DefaultConfig("folder"), &fakeProvider{})
	a.session = next
	if _, err = call(a, ctx, "read_cells", json.RawMessage(`{"id":"demo","tab":"Data","range":"A1"}`)); err != nil || f.refreshes != 4 {
		t.Fatalf("refresh failed %v", err)
	}
	if next.Disconnect() != nil || saved.Refresh != "" || next.Status(ctx).Connected {
		t.Fatal("disconnect failed")
	}
	f.permission = "other"
	if _, err = next.Begin(ctx, "code"); err == nil {
		t.Fatal("unexpected scope accepted")
	}
}

func TestUnauthorizedRetryLimit(t *testing.T) {
	f := mock(t)
	a := connected(t, f)
	f.always401 = true
	_, err := call(a, context.Background(), "read_cells", json.RawMessage(`{"id":"demo","tab":"Data","range":"A1"}`))
	if !errors.Is(err, google.ErrUnauthorized) || f.refreshes != 2 {
		t.Fatalf("retry count %d, error %v", f.refreshes, err)
	}
}

func TestPickerGuards(t *testing.T) {
	f := mock(t)
	cfg := credentials.Data{ClientID: "example", Secret: "private-secret"}
	settings := config.DefaultConfig("folder")
	settings.OAuth.Origin = "http://127.0.0.1:51312"
	settings.OAuth.Address = "127.0.0.1:51312"
	a := New(t.Context(), settings, &fakeProvider{})
	a.session = auth.New(google.NewClient(f, config.Defaults().GoogleRequest), "folder", cfg, func(next credentials.Data) error { cfg = next; return nil }, settings.Timing.Auth, settings.OAuth)
	a.picker = &picker{path: "/nonce", deadline: time.Now().Add(time.Minute)}
	request := func(method, path, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, a.oauth.Origin+path, strings.NewReader(body))
		r.RequestURI = path
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Requested-With", "XmlHttpRequest")
		w := httptest.NewRecorder()
		a.handlePicker(w, r)
		return w
	}
	if request("POST", "/nonce", "https://example.org", "{}").Code != 403 {
		t.Fatal("cross-origin POST allowed")
	}
	if request("GET", "/other", "", "").Code != 404 {
		t.Fatal("wrong nonce allowed")
	}
	w := request("GET", "/nonce", "", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), cfg.Secret) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unsafe picker page")
	}
	w = request("POST", "/nonce", a.oauth.Origin, `{"action":"begin","code":"demo"}`)
	var selection auth.Selection
	if f.redirect != settings.OAuth.Origin {
		t.Fatal("configured origin not used in OAuth exchange")
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &selection) != nil || selection.Ticket == "" {
		t.Fatal("selection failed")
	}
	body := `{"action":"select","ticket":"` + selection.Ticket + `","id":"demo"}`
	if request("POST", "/nonce", a.oauth.Origin, body).Code != 200 || cfg.Refresh != "saved" {
		t.Fatal("failed to persist")
	}
	if request("POST", "/nonce", a.oauth.Origin, body).Code != 404 {
		t.Fatal("nonce reused")
	}
}

func call(a *Connector, ctx context.Context, name string, raw json.RawMessage) (any, error) {
	return a.session.WithClient(ctx, func(c *sheets.Client) (any, error) {
		switch name {
		case "list_sheets":
			return listSheets(c, ctx, struct{}{})
		case "read_cells":
			var r sheets.ReadRequest
			if err := json.Unmarshal(raw, &r); err != nil {
				return nil, err
			}
			return c.ReadCells(ctx, r)
		case "update_cells":
			var r sheets.UpdateRequest
			if err := json.Unmarshal(raw, &r); err != nil {
				return nil, err
			}
			return c.UpdateCells(ctx, r)
		default:
			var r sheets.Links
			if err := json.Unmarshal(raw, &r); err != nil {
				return nil, err
			}
			if name == "set_links" {
				return c.SetLinks(ctx, r)
			}
			return c.InspectLinks(ctx, r)
		}
	})
}

func testMCPClient(t *testing.T, a *Connector) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	server, err := a.Server()
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ss.Close(); err != nil {
			t.Error(err)
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Error(err)
		}
	})
	return cs
}

func TestMCP(t *testing.T) {
	ctx := t.Context()
	cs := testMCPClient(t, connected(t, mock(t)))
	list, err := cs.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 10 {
		t.Fatalf("tools: %v %v", list, err)
	}
	for _, tool := range list.Tools {
		a := tool.Annotations
		readOnly := tool.Name == "list_sheets" || tool.Name == "read_cells" || tool.Name == "inspect_links" || tool.Name == "session_status"
		if a == nil || a.ReadOnlyHint != readOnly || (!readOnly && (a.DestructiveHint == nil || !*a.DestructiveHint)) {
			t.Errorf("unexpected annotations for %s: %+v", tool.Name, a)
		}
	}
	for _, test := range []struct{ name, args, expected string }{
		{"read_cells", `{"id":"demo","tab":"Data","range":"A1"}`, "42"},
		{"update_cells", `{"id":"demo","tab":"Data","range":"A1","values":[["=1+1"]]}`, "updatedCells"},
		{"set_links", `{"id":"demo","links":[{"tab":"Data","cell":"B2","targetTab":"Data","targetCell":"A1","expected":{"stringValue":"old"},"expectedHref":null}]}`, "updated"},
		{"lock", "{}", "locked"},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: json.RawMessage(test.args)})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, test.expected) {
			t.Fatalf("%s: %v", test.name, res.Content[0])
		}
	}
}

func TestMissingTrashStatus(t *testing.T) {
	f := mock(t)
	a := connected(t, f)
	f.omitTrashed = true
	_, err := call(a, t.Context(), "update_cells", json.RawMessage(`{"id":"demo","tab":"Data","range":"A1","values":[["blocked"]]}`))
	if err == nil || f.write != "" {
		t.Fatal("missing trash status allowed a write")
	}
}

func TestCancelledWait(t *testing.T) {
	a := New(t.Context(), config.DefaultConfig("folder"), &fakeProvider{})
	if err := a.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer a.release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConfiguredTimeouts(t *testing.T) {
	timing := config.Defaults()
	timing.GoogleRequest = 7 * time.Second
	timing.ShutdownWait = 20 * time.Millisecond
	cfg := config.DefaultConfig("folder")
	cfg.Timing = timing
	c := New(t.Context(), cfg, &fakeProvider{})
	if c.http.Timeout != timing.GoogleRequest {
		t.Fatalf("Google timeout: %s", c.http.Timeout)
	}
	if err := c.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer c.release()
	if err := c.Close(); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("shutdown wait: %v", err)
	}
}
