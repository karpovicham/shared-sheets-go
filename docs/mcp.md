# How Shared Sheets uses MCP

The **Model Context Protocol (MCP)** defines how a client discovers and calls tools. Codex is the client. Shared Sheets is the server. MCP defines `tools/call`, while this project defines `update_cells`, its arguments and its access checks.

For installation, see [Configure Codex](codex.md). The examples below use MCP revision `2025-11-25` and illustrative request IDs. Codex handles these messages for you.

## Transport and lifecycle

Codex launches [the executable](../main.go) as a child process. The [Go MCP SDK](https://github.com/modelcontextprotocol/go-sdk) reads one JSON-RPC 2.0 message per line from stdin and writes replies to stdout. The temporary HTTP page is for Google sign-in and file selection. Codex communicates with the server over [stdio](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports).

| Message | What happens |
| --- | --- |
| `initialize` | Client and server agree on a protocol version and exchange capabilities. |
| `notifications/initialized` | The client signals that it is ready. This notification has no request ID or response. |
| `tools/list` | The server returns tool definitions with descriptions, input schemas and annotations. Discovery requires no Google sign-in. |
| `tools/call` | Codex names one tool and supplies arguments. The server returns a result with the matching request ID. |

When Codex closes stdin, the server shuts down and releases the helper. See the [MCP lifecycle](https://modelcontextprotocol.io/specification/2025-11-25/basic/lifecycle) and [shutdown tests](../main_test.go).

## Sequence diagram

This example starts with a saved Google authorization and a new Codex session. The user asks Codex to change `Tasks!B2` from “In progress” to “Done” only if the task and status match the [README example](../README.md#how-codex-uses-mcp).

```mermaid
sequenceDiagram
    participant C as Codex
    participant M as MCP server
    participant K as Keychain helper
    participant A as Google OAuth
    participant D as Drive API
    participant S as Sheets API

    Note over C,M: Start the server and discover tools
    C->>M: Launch shared-sheets-go over stdio
    C->>M: initialize
    M-->>C: Protocol version and capabilities
    C->>M: notifications/initialized
    C->>M: tools/list
    M-->>C: Tools and their input schemas

    Note over C,S: First protected call
    C->>M: tools/call · list_sheets
    M->>K: Start helper and request Mac approval
    K-->>M: Saved credentials and selected file ID
    M->>A: Exchange refresh token
    A-->>M: Short-lived access token
    M->>D: Verify the selected spreadsheet and folder
    D-->>M: File metadata
    M-->>C: Spreadsheet ID and name

    Note over C,S: Check the task and original cell value
    C->>M: tools/call · read_cells Tasks!A2:B2
    M->>S: Read displayed values
    S-->>M: Task and status
    M-->>C: Displayed values
    C->>M: tools/call · inspect_links Tasks!B2
    M->>S: Read the underlying cell value and link
    S-->>M: Cell data
    M-->>C: Entered value or formula and link

    alt Task and literal status match
        C->>M: tools/call · update_cells Tasks!B2
        M->>M: Validate the target range and values
        M->>D: Recheck file ID, type, parent and trash status
        D-->>M: Current metadata
        alt File still allowed
            M->>S: Write Done to B2 using RAW
            S-->>M: Update result
            M-->>C: Updated range and cell count
            C->>M: tools/call · read_cells Tasks!B2
            M->>S: Read B2 again
            S-->>M: Current value
            M-->>C: Value for Codex to verify
        else File moved or trashed
            M-->>C: Tool error, no write sent
        end
    else Task or status differs
        C->>C: Skip the write and explain why
    end
```

Only the Codex–server messages use MCP. The server talks to the helper through private pipes and to Google over HTTPS. For clarity, the diagram groups the initial Drive checks and omits the repeated Drive check before each read.

## A request and its response

Here is a complete [tool call](https://modelcontextprotocol.io/specification/2025-11-25/server/tools) after initialization. The `lock` tool ends this process’s unlocked session and keeps the saved Google authorization.

**Codex → server**

```json
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"lock","arguments":{}}}
```

**Server → Codex**

```json
{"jsonrpc":"2.0","id":4,"result":{"content":[{"type":"text","text":"\"Connector locked.\""}]}}
```

The [tool handlers](../internal/connector/tools.go) encode their results as JSON inside MCP text content. That is why the string above contains escaped quotes.

## From a prompt to a spreadsheet edit

For the [README example](../README.md#how-codex-uses-mcp), Codex can call `list_sheets` to obtain the selected file ID, `read_cells` to check the task and `inspect_links` to distinguish a literal status from a formula. If the conditions match, it can send this request.

```json
{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"update_cells","arguments":{"id":"selected-spreadsheet-id","tab":"Tasks","range":"B2","values":[["Done"]]}}}
```

The outer `id` matches the response to the request. The inner `id` identifies the spreadsheet. The SDK validates the [tool schema](../internal/connector/tools.json). The server obtains an approved session, [checks the file against Drive](../internal/sheets/client.go) and [writes literal values](../internal/sheets/cells.go) within the specified range.

Codex can call `read_cells` again to verify the result. The condition check and write are separate requests. Another editor can change the cell between them.

## Extending count formulas

Use `extend_formula_ranges` when a dashboard stops counting new rows. The [server](../internal/sheets/formulas.go) builds the new formula from the one already stored in the cell. It preserves the function, source tab, columns, starting rows and criteria. Ordinary `update_cells` writes stay literal, even for text starting with `=`.

### Choose how far to count

| Choose one argument | Existing range | Result | When to use it |
| --- | --- | --- | --- |
| `"lastRow": 32` | `Projects!E5:E30` | `Projects!E5:E32` | Stop at a specific row before notes or subtotals. The row must be later and inside the grid. |
| `"openEnded": true` | `Projects!E5:E30` | `Projects!E5:E` | Include future rows automatically. Check the rest of the column for unrelated values first. |

### Preview and apply

1. Get the selected file ID from `list_sheets`. Call `inspect_links` for the target cells and copy each exact `value.formulaValue` into `expectedFormula`. A displayed total alone cannot identify the formula.
2. Call `extend_formula_ranges` with the following example arguments, substituting the selected file ID and actual formulas. Omitting `apply` also gives a read-only preview.

```json
{
  "id": "selected-spreadsheet-id",
  "tab": "Dashboard",
  "sourceTab": "Projects",
  "openEnded": true,
  "cells": [
    {
      "cell": "B10",
      "expectedFormula": "=COUNTA(Projects!E5:E30)"
    },
    {
      "cell": "C10",
      "expectedFormula": "=COUNTIFS(Projects!E5:E30,\"?*\",Projects!G5:G30,\"Done\")"
    }
  ],
  "apply": false
}
```

3. Review the returned `changes`. In this example, both counts should start at row 5 and use the same end boundary.

| Cell | Expected `after` formula |
| --- | --- |
| B10 | `=COUNTA(Projects!E5:E)` |
| C10 | `=COUNTIFS(Projects!E5:E,"?*",Projects!G5:G,"Done")` |

4. After approval, repeat the same arguments with `"apply": true`. Keep client approval enabled. The flag requests a write and the server does not require a prior preview.
5. Check `applied`, inspect both saved formulas with `inspect_links` and compare the totals from `read_cells` with the source rows.

### What the server checks

- Each request targets 1–20 distinct, unlinked formula cells on one tab. All references must point to a different tab in the selected spreadsheet.
- The parser accepts simple uppercase `COUNTA`, `COUNTIF` and two-condition `COUNTIFS` with bounded, single-column A1 ranges and plain quoted text criteria where applicable. Paired ranges must cover the same rows. Already open ranges, nested functions, external references and arbitrary replacements are rejected.
- On apply, the server reads the cells again. If any formula differs from its expected value, the entire request stops before writing. Inspect the cells and review a fresh preview before retrying.
- The server rechecks the selected file, folder, type and trash status before submitting one batch. Only the target cells’ entered values change. The read and write are separate, so a concurrent edit between them can still be overwritten.

## Handling failures

- A JSON-RPC `error` indicates a protocol failure, such as an unknown method.
- A tool can return `result.isError: true` when an operation fails, for example if the selected file has moved outside the configured folder.
- If a write times out, check the target cells before retrying. Google may have applied the change before the response was lost.

[Back to the README](../README.md)
