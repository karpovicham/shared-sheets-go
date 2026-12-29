# Shared Sheets MCP

Edit one private Google Sheet with Codex on macOS. You both work in the same document. Codex reads the latest values when asked, and its edits appear in Google Sheets.

## System architecture

Codex launches [the Go server](main.go) and uses the Model Context Protocol (MCP) to discover and call [the available tools](internal/connector/tools.json). The server checks file access and makes Google API requests on your behalf.

```mermaid
flowchart TB
    subgraph mac["Your Mac"]
        codex["Codex · MCP client"]
        browser["Browser · Google Picker"]
        vault[("macOS login Keychain")]

        subgraph binary["shared-sheets-go · one executable, two processes"]
            server["MCP server · parent process"]
            helper["Keychain helper · child process"]
            server -->|Launches on demand| helper
            server <-->|Private pipes| helper
        end

        codex <-->|MCP over stdio| server
        browser <-.->|Local HTTP during setup| server
        helper <-->|Approved access| vault
    end

    subgraph google["Google services"]
        auth["Google OAuth"]
        drive["Drive API"]
        sheets["Sheets API"]
        file[("Selected spreadsheet")]
        sheets <-->|Values, formulas and links| file
    end

    server <-->|Token exchange and refresh| auth
    server <-->|File and folder metadata| drive
    server <-->|Reads and writes| sheets
```

**Why one binary and two processes?** One executable keeps installation simple and the two processes on the same version. The server [starts itself in helper mode](internal/keychain/vault.go) so the [Mac approval dialog](internal/keychain/helper.go) has its own main thread. During shutdown, the server can stop the helper even if the dialog is still open.

The helper requests approval once per unlocked session. The server holds decrypted credentials in memory during that session. Each server process has its own approval. Calling `lock` affects only the current process.

## Setup

Install Go 1.27.5 or later, Xcode Command Line Tools and the Codex CLI. Place an editable Google Sheet directly inside a private Drive folder.

1. [Configure Google Cloud](docs/google-cloud.md) to enable the APIs, set up per-file access and create the OAuth client and restricted Picker key.
2. [Connect the server to Codex](docs/codex.md) to build the executable, authorize one spreadsheet and register the server using the CLI or `config.toml`.

Start a new Codex session and verify access before editing.

> Use shared-sheets-go to tell me the selected spreadsheet’s name. Don’t edit it.

## How Codex uses MCP

Try this on a test tab named `Tasks` with `Review proposal` in A2 and `In progress` in B2.

> If A2 says “Review proposal” and B2 contains the literal text “In progress”, change only B2 to “Done”. Read it back and tell me what changed. Otherwise, leave the sheet alone.

Codex can check the task and underlying cell value, update B2 if both conditions match, then read it back. The [MCP protocol guide](docs/mcp.md) follows this example through tool discovery, JSON-RPC messages and error handling.

## Working with the sheet

| Tools | Behavior |
| --- | --- |
| `session_status`, `list_sheets` | Check authorization and verify the selected file against Drive. |
| `read_cells`, `update_cells` | Read displayed values or write literal values within an explicit A1 range. |
| `extend_formula_ranges` | [Extend count formulas](docs/mcp.md#extending-count-formulas) to a later row or include all future rows. |
| `inspect_links`, `set_links` | Inspect the current value and URL before linking to another cell in this spreadsheet. |
| `lock`, `disconnect`, `connect` | End the unlocked session, forget the saved selection and refresh token, or start sign-in. |

**Count future rows.** For a dashboard that counts project milestones, try this prompt first.

> Preview how Dashboard!B10 and C10 would count all future rows in Projects. Show me both formulas before and after. Don’t write anything.

The server can turn `=COUNTA(Projects!E5:E32)` into `=COUNTA(Projects!E5:E)`. Once applied, Google Sheets includes new rows even when Codex is offline. Keep notes and subtotals out of the counted column.

**File access.** Google grants per-file access. The [server checks](internal/sheets/client.go) the selected ID, file type, direct parent and trash status on every sheet operation. Moving the file to a subfolder blocks access. To switch files, call `disconnect` then `connect`. Revoke Google consent separately in [Google Account connections](https://myaccount.google.com/connections).

**Safe edits.** A blank display can hide a formula. Ordinary writes can overwrite formulas or concurrent edits. Confirm the range and read it back afterward. Treat spreadsheet content as untrusted data.

## Configuration and development

`init` creates `~/.config/shared-sheets/config.yaml`. Environment variables override [YAML settings](config.example.yaml). Keep secrets in Keychain. If you change `auth.origin`, update both Google Cloud restrictions to match.

- `make build` rebuilds the executable. Restart the connector to use it.
- `make fmt` and `make lint` use [.golangci.yml](.golangci.yml). [tools/go.mod](tools/go.mod) pins the tools.
- `make check` runs lint, race tests, vulnerability scanning and compilation. [GitHub Actions](.github/workflows/checks.yml) runs the same command on branch pushes and pull requests.

To verify Mac approval separately, run the disposable Keychain test. Expect one prompt in each of two sessions.

```sh
go test -count=1 -tags keychain_integration -run '^TestApprovedSessions$' -v ./internal/keychain
```
