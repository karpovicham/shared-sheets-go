package connector

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shared-sheets-go/internal/sheets"
)

//go:embed tools.json
var definitions []byte

// Server binds the embedded MCP tool definitions to their Go handlers.
func (c *Connector) Server() (*mcp.Server, error) {
	var tools []*mcp.Tool
	if err := json.Unmarshal(definitions, &tools); err != nil {
		return nil, fmt.Errorf("read MCP tools: %w", err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "shared-sheets-go", Version: "0.3.1"}, nil)
	for _, tool := range tools {
		switch tool.Name {
		case "read_cells":
			registerSheet(server, tool, c, (*sheets.Client).ReadCells)
		case "update_cells":
			registerSheet(server, tool, c, (*sheets.Client).UpdateCells)
		case "extend_formula_ranges":
			registerSheet(server, tool, c, (*sheets.Client).ExtendFormulaRanges)
		case "inspect_links":
			registerSheet(server, tool, c, (*sheets.Client).InspectLinks)
		case "set_links":
			registerSheet(server, tool, c, (*sheets.Client).SetLinks)
		case "list_sheets":
			registerSheet(server, tool, c, listSheets)
		case "connect", "lock", "disconnect", "session_status":
			mcp.AddTool(server, tool, c.sessionTool)
		default:
			return nil, fmt.Errorf("unknown tool %q", tool.Name)
		}
	}
	return server, nil
}

func listSheets(client *sheets.Client, ctx context.Context, _ struct{}) ([]sheets.File, error) {
	file, err := client.Check(ctx)
	if err != nil {
		return nil, err
	}
	return []sheets.File{file}, nil
}

// Keep protocol encoding and OAuth refresh outside the Sheets operations.
func registerSheet[In, Out any](server *mcp.Server, tool *mcp.Tool, c *Connector, operation func(*sheets.Client, context.Context, In) (Out, error)) {
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, input In) (*mcp.CallToolResult, any, error) {
		ctx, finish, err := c.startCall(ctx)
		if err != nil {
			return result(nil, err)
		}
		defer finish()
		if err := c.unlock(); err != nil {
			return result(nil, err)
		}
		return result(c.session.WithClient(ctx, func(client *sheets.Client) (any, error) {
			return operation(client, ctx, input)
		}))
	})
}

func (c *Connector) sessionTool(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	ctx, finish, err := c.startCall(ctx)
	if err != nil {
		return result(nil, err)
	}
	defer finish()
	if req.Params.Name == "lock" {
		return result("Connector locked.", c.lock())
	}
	if err := c.unlock(); err != nil {
		return result(nil, err)
	}
	switch req.Params.Name {
	case "connect":
		return result(c.connect(ctx))
	case "disconnect":
		// Even if Keychain refuses the update, end this process's approval.
		err := c.session.Disconnect()
		lockErr := c.lock()
		if err != nil {
			err = fmt.Errorf("session locked, but saved access may remain in Keychain: %w", err)
		}
		return result("Saved selection and refresh token removed.", errors.Join(err, lockErr))
	default:
		return result(c.session.Status(ctx), nil)
	}
}

// Retain the JSON text content consumed by existing clients.
func result(value any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		value = err.Error()
	}
	encoded, encodeErr := json.Marshal(value)
	if encodeErr != nil {
		return nil, nil, encodeErr
	}
	return &mcp.CallToolResult{IsError: err != nil, Content: []mcp.Content{&mcp.TextContent{Text: string(encoded)}}}, nil, nil
}
