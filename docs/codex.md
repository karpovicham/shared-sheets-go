# Configure Shared Sheets MCP in Codex

Build and authorize the server once, then choose **either** the [Codex CLI](#option-a-codex-cli) or [config.toml](#option-b-configtoml) to register it. Both methods tell Codex to launch the same local executable over standard input and output (stdio).

If the server already works in Codex, skip to [Verify the connection](#verify-the-connection).

## 1. Build and authorize

You need macOS, Xcode Command Line Tools, Go 1.27.5 or later and the Codex CLI. Complete steps 1–4 of the [Google Cloud guide](google-cloud.md) first. Leave your spreadsheet directly inside the private Drive folder you want to use.

Open Terminal in the repository root, where `go.mod` and `Makefile` are located. Check that all four commands are available before continuing.

```sh
command -v clang go make codex
```

If each command has a path, test and build the server, then start Google authorization.

```sh
codex --version
make test
make build
./shared-sheets-go init
```

1. Enter your Drive folder URL or ID when prompted. The server creates `~/.config/shared-sheets/config.yaml` on first use and preserves existing settings.
2. Approve the Mac prompt. Enter the OAuth client ID and secret in the native dialog if requested.
3. Open the temporary link printed in Terminal. Enter the restricted Picker key, sign in and choose one spreadsheet. Wait for the command to finish. The server verifies the selected file and token refresh before saving the connection. A valid saved authorization can skip this step.

**What goes where?** Codex needs only the executable path. The server reads its folder and timeouts from YAML and stores OAuth credentials, the refresh token and selected file ID in macOS Keychain. Keep credentials and temporary sign-in links out of Codex configuration and chat.

## 2. Register the server

### Option A. Codex CLI

Run this from the same repository root.

```sh
codex mcp add shared-sheets-go -- "$PWD/shared-sheets-go"
```

The `--` separates the server name from the command Codex will launch. Your shell expands `$PWD` into an absolute path, and the quotes preserve spaces. The CLI saves the registration for you. Continue to [verification](#verify-the-connection).

### Option B. config.toml

Print the executable path from the repository root.

```sh
printf '%s\n' "$PWD/shared-sheets-go"
```

Open your user configuration at `~/.codex/config.toml`, or `$CODEX_HOME/config.toml` if you set a custom Codex home. Add the following table at the end of the file. If it already exists, edit it in place. Preserve unrelated settings.

```toml
[mcp_servers.shared-sheets-go]
command = "/Users/yourname/dev/shared-sheets-go/shared-sheets-go"
```

Replace the example path with the exact output from Terminal, keeping the quotes. The final `shared-sheets-go` is the executable. Use the absolute path instead of a shell variable in TOML.

For access in one trusted project only, put the table in that project's `.codex/config.toml` instead of your user configuration. Run Codex from that project. See [OpenAI’s MCP configuration guide](https://developers.openai.com/codex/mcp/).

## Verify the connection

First check the registration in Terminal.

```sh
codex mcp list
codex mcp get shared-sheets-go
```

Look for `enabled: true`, `transport: stdio` and the correct executable path. This confirms configuration. To check that the server starts and Google access works, start a new local Codex session and try this request.

> Use shared-sheets-go to call list_sheets. Tell me the selected spreadsheet’s name without reading or changing any cells.

Approve the Mac prompt for the new session. Confirm the returned name matches the file you selected. The server checks Drive metadata for this request.

## Troubleshooting and removal

| Symptom | What to check |
| --- | --- |
| Codex cannot start the server | From the repository root, run `make build`. Compare the absolute path with `codex mcp get shared-sheets-go`. Update the registration if you moved the binary. |
| The server is listed but tools are missing | Start a new local Codex session. For project configuration, check that you opened the correct trusted project. |
| The server exits after setup | Register the executable alone. The `init` argument is for interactive setup. The temporary browser URL is for Google sign-in. |
| You replaced your OAuth client | Run `./shared-sheets-go --configure` to replace the saved client credentials and clear the previous selection for this folder. Then run `./shared-sheets-go init` to sign in again. |
| Google asks for authorization again | Run `./shared-sheets-go init` from the repository root. See [Google Cloud troubleshooting](google-cloud.md#troubleshooting). |

To remove the user-level registration, run `codex mcp remove shared-sheets-go`. For a project-only registration, remove its TOML table. Restart Codex to stop using it. Removing a registration leaves Keychain data and Google consent intact. If you also want to forget the saved selection and refresh token, call `disconnect` before removal. Revoke consent separately in [Google Account connections](https://myaccount.google.com/connections).

[Back to the README](../README.md)
