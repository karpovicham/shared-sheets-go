# Google Cloud setup for Shared Sheets MCP

Use your existing Google account to connect one private Google Sheet. You need edit access to the sheet and permission to create credentials in a Google Cloud project. You can leave Drive sharing set to **Restricted**.

This guide uses the [default settings](../config.example.yaml). If the connector is already working, you can skip setup.

## 1. Create a project and enable the APIs

[Create a Google Cloud project](https://console.cloud.google.com/projectcreate) or select an existing one. A dedicated project makes it easier to review and revoke this connector’s permissions. Check the project selector at the top of the console before each step. The OAuth client and Picker key must belong to the same project.

Open **APIs & Services → Library**. Open each API below and click **Enable**. If the page shows **Manage**, the API is already enabled.

| API | Why the server uses it |
| --- | --- |
| [Google Drive API](https://console.cloud.google.com/apis/library/drive.googleapis.com) | Check the selected file’s ID, type, parent folder and trash status. |
| [Google Sheets API](https://console.cloud.google.com/apis/library/sheets.googleapis.com) | Read and update cells and native hyperlinks. |
| [Google Picker API](https://console.cloud.google.com/apis/library/picker.googleapis.com) | Let you select one spreadsheet in a browser. |

Enabling APIs makes them available to the project. You grant file access later, when you sign in and choose a file.

## 2. Configure consent and access

1. Open [Google Auth Platform → Branding](https://console.cloud.google.com/auth/branding). If prompted, click **Get started**. Enter an app name you will recognize during sign-in, such as **Shared Sheets MCP**, and your support and contact email addresses.
2. For a personal Google account, choose **External** and finish creating the app. For an organization-only Workspace project, **Internal** may be available.
3. For an external app in **Testing**, open [Audience](https://console.cloud.google.com/auth/audience). Under **Test users**, choose **Add users**, enter the Google account that will edit the sheet and save.
4. Open [Data Access](https://console.cloud.google.com/auth/scopes) and choose **Add or remove scopes**. Search for the following scope. Select it, click **Update**, then **Save**.

```text
https://www.googleapis.com/auth/drive.file
```

**Check the result.** For a new dedicated project, you should see just `drive.file` under non-sensitive scopes. The connector accepts this scope only. It also covers Sheets operations on authorized files. Leave the broader `drive` and `spreadsheets` scopes unchecked.

**What Google allows.** Consent can mention creating, editing and deleting files. Google’s [per-file scope](https://developers.google.com/workspace/drive/api/guides/api-specific-auth) applies to files used with this app. It does not enforce a folder boundary. Picker may grant access to a file before the connector validates it, so select only the intended spreadsheet.

**What the server allows.** The [Drive check](../internal/sheets/client.go) accepts one selected Google Sheet directly inside the configured folder. A file in a subfolder, a trashed file or a different spreadsheet fails the check. Adding another sheet to the folder does not authorize it. The [MCP tools](../internal/connector/tools.json) expose no file deletion operation.

## 3. Create the OAuth client

Open [Google Auth Platform → Clients](https://console.cloud.google.com/auth/clients) and click **Create client**.

| Setting | Value |
| --- | --- |
| Application type | **Web application** |
| Name | A recognizable name such as `Shared Sheets local` |
| Authorized JavaScript origins | `http://127.0.0.1:48237` |
| Authorized redirect URIs | Leave empty for this popup flow. |

If Google offers **Use this client for an AI-powered agent**, this dedicated Codex client fits that use. [Google’s client setup guide](https://developers.google.com/workspace/guides/create-credentials) explains the option.

Click **Create**. Save the **client ID** and **client secret** in a password manager while they are visible. Enter them in the Mac dialog during setup. You do not need a downloaded JSON file or a service account.

The Go server runs locally, but the [sign-in page](../internal/connector/authorize.html) uses Google’s [browser popup flow](https://developers.google.com/identity/oauth2/web/guides/use-code-model). Register the exact origin above without a trailing slash, wildcard or temporary sign-in path.

## 4. Create a restricted Picker API key

Open [APIs & Services → Credentials](https://console.cloud.google.com/apis/credentials). Choose **Create credentials → API key**. Give the key a recognizable name. If the console creates it immediately, open the key to edit its restrictions.

1. Under **Application restrictions**, select **Websites**.
2. Under **Website restrictions**, add both entries below as separate rows.
3. Under **API restrictions**, choose **Restrict key** and select **Google Picker API** only. Save.

```text
http://127.0.0.1:48237/*
https://docs.google.com/*
```

The first entry allows the local page. The second allows the embedded Picker hosted by Google. Omitting it can cause an invalid developer key error. [Google Picker setup](https://developers.google.com/workspace/drive/picker/guides/web-picker)

The browser key identifies the project. Enter it in **Google Picker API key** on the local page. Keep the OAuth client secret in the Mac dialog. Never paste either credential into chat, Git, YAML or a shell command.

## 5. Connect the spreadsheet

Place a native Google Sheet directly inside your chosen Drive folder. Continue with [Configure Shared Sheets MCP in Codex](codex.md) to build the server, sign in, register it and verify the selected file.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Google blocks sign-in | Confirm the signed-in account is listed under **Audience → Test users**. A Workspace administrator can also restrict third-party apps. |
| Origin mismatch | Match the OAuth JavaScript origin to `auth.origin` exactly. Google treats `localhost` and `127.0.0.1` as different hosts. |
| Invalid Picker key | Confirm the key and client use the same project. Check both website entries and the Picker API restriction. |
| Folder check fails | Check the file’s direct parent in Drive. Select the actual Google Sheet, not a shortcut or an Excel file. |
| Sign-in returns after a week | For an external app in Testing with `drive.file`, Google issues [refresh tokens that expire after seven days](https://developers.google.com/identity/protocols/oauth2#expiration). Reconnect to renew consent. |
| Local port is busy | Close the other sign-in session or change `auth.origin` in the YAML file. Update the OAuth origin and local website restriction to match the new port. Keep the Google Docs entry. |

[Back to the README](../README.md)
