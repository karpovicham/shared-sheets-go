// Package credentials defines the boundary between the connector and its
// persistent credential store. A session is scoped to one Drive folder.
package credentials

import "context"

// Data retains the existing JSON format so current Keychain items still work.
// Do not log this value or return it as an MCP response.
type Data struct {
	ClientID string   `json:"client_id"`
	Secret   string   `json:"client_secret"`
	Refresh  string   `json:"refresh_token,omitempty"`
	IDs      []string `json:"ids,omitempty"`
}

type Mode string

const (
	Unlock     Mode = "unlock"
	Initialize Mode = "init"
	Configure  Mode = "configure"
)

// Provider asks for local approval once per Open. The caller owns the returned
// store and must close it on lock, disconnect, failed setup or shutdown.
type Provider interface {
	Open(ctx context.Context, folder string, mode Mode) (Store, Data, error)
}

// Store persists updates within the current approval. The connector serializes
// calls. Close ends the approval and leaves saved credentials intact.
type Store interface {
	Save(Data) error
	Close() error
}
