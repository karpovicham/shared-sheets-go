// Package sheets limits Google operations to one verified file in one folder.
package sheets

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/oauth2"

	"google.golang.org/api/option"
	api "google.golang.org/api/sheets/v4"

	"shared-sheets-go/internal/google"
)

const MIME = "application/vnd.google-apps.spreadsheet"

var validID = regexp.MustCompile("^[A-Za-z0-9_-]+$")

func ValidFolder(id string) bool {
	return validID.MatchString(id) && id != "root" && id != "YOUR_DRIVE_FOLDER_ID" &&
		!strings.HasPrefix(id, "GOCSPX-") && !strings.HasPrefix(id, "AIza")
}

type Client struct {
	http       *http.Client
	sheets     *api.SpreadsheetsService
	folder, id string
}

type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// New uses only the supplied short-lived token. The SDK cannot discover a
// different account or refresh credentials outside the approved session.
func New(ctx context.Context, base *http.Client, folder, id, token string) (*Client, error) {
	if !ValidFolder(folder) || !validID.MatchString(id) || token == "" {
		return nil, errors.New("invalid folder, file or token")
	}
	client := *base
	client.Transport = &oauth2.Transport{
		Base:   base.Transport,
		Source: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}),
	}
	opt := option.WithHTTPClient(&client)
	s, err := api.NewService(ctx, opt)
	if err != nil {
		return nil, errors.New("cannot initialize Sheets client")
	}
	return &Client{http: &client, sheets: s.Spreadsheets, folder: folder, id: id}, nil
}

// Drive's generated File.Trashed is a bool. Decode this one metadata call
// directly so a missing field fails closed instead of looking like false.
func (c *Client) Check(ctx context.Context) (File, error) {
	var file struct {
		File
		MIMEType string `json:"mimeType"`
		Parents  []string
		Trashed  *bool
	}
	endpoint := "https://www.googleapis.com/drive/v3/files/" + c.id + "?fields=id,name,mimeType,parents,trashed"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return File{}, errors.New("invalid Drive request")
	}
	if err := google.Do(c.http, req, &file); err != nil {
		return File{}, err
	}
	if file.ID != c.id || file.MIMEType != MIME || file.Trashed == nil || *file.Trashed || !slices.Contains(file.Parents, c.folder) {
		return File{}, errors.New("select a Google spreadsheet directly inside the configured folder")
	}
	return file.File, nil
}

func (c *Client) guard(ctx context.Context, id string) error {
	if id != c.id {
		return errors.New("select this file in Google Picker first")
	}
	_, err := c.Check(ctx)
	return err
}
