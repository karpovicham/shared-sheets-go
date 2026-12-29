package sheets

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	api "google.golang.org/api/sheets/v4"

	"shared-sheets-go/internal/google"
)

var singleCell = regexp.MustCompile("^([A-Z]{1,3})([1-9][0-9]{0,6})$")

func position(cell string) (int64, int64, error) {
	m := singleCell.FindStringSubmatch(cell)
	if m == nil {
		return 0, 0, errors.New("expected one A1 cell")
	}
	row, _ := strconv.ParseInt(m[2], 10, 64)
	var col int64
	for _, ch := range m[1] {
		col = col*26 + int64(ch) - 64
	}
	return row - 1, col - 1, nil
}

type ReadRequest struct {
	ID    string `json:"id"`
	Tab   string `json:"tab"`
	Range string `json:"range"`
}

type UpdateRequest struct {
	ReadRequest
	Values [][]any `json:"values"`
}

func a1(tab, cell string) string { return "'" + strings.ReplaceAll(tab, "'", "''") + "'!" + cell }

// An explicit A1 range is the full write boundary, including a single cell.
func (r ReadRequest) bounds() (height, width int64, err error) {
	first, last, span := strings.Cut(r.Range, ":")
	if !span {
		last = first
	}
	top, left, startErr := position(first)
	bottom, right, endErr := position(last)
	if r.Tab == "" || startErr != nil || endErr != nil || bottom < top || right < left {
		return 0, 0, errors.New("use an A1 range")
	}
	return bottom - top + 1, right - left + 1, nil
}

func (c *Client) address(ctx context.Context, r ReadRequest, rows [][]any) (string, error) {
	height, width, err := r.bounds()
	if err != nil {
		return "", err
	}
	if int64(len(rows)) > height {
		return "", errors.New("too many rows for the requested range")
	}
	for _, row := range rows {
		if int64(len(row)) > width {
			return "", errors.New("too many columns for the requested range")
		}
	}

	if err := c.guard(ctx, r.ID); err != nil {
		return "", err
	}
	return a1(r.Tab, r.Range), nil
}

func (c *Client) ReadCells(ctx context.Context, r ReadRequest) (*api.ValueRange, error) {
	address, err := c.address(ctx, r, nil)
	if err != nil {
		return nil, err
	}
	result, err := c.sheets.Values.Get(c.id, address).Context(ctx).Do()
	return result, google.SafeError(ctx, err)
}

func validRows(rows [][]any) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if len(row) == 0 {
			return false
		}
		for _, value := range row {
			switch value.(type) {
			case string, bool, float64:
			default:
				return false
			}
		}
	}
	return true
}

func (c *Client) UpdateCells(ctx context.Context, r UpdateRequest) (*api.UpdateValuesResponse, error) {
	if !validRows(r.Values) {
		return nil, errors.New("expected rows of cell values")
	}
	address, err := c.address(ctx, r.ReadRequest, r.Values)
	if err != nil {
		return nil, err
	}
	body := &api.ValueRange{Values: r.Values}
	result, err := c.sheets.Values.Update(c.id, address, body).ValueInputOption("RAW").Context(ctx).Do()
	return result, google.SafeError(ctx, err)
}
