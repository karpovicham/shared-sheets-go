package sheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"

	api "google.golang.org/api/sheets/v4"

	"shared-sheets-go/internal/google"
)

type Links struct {
	ID    string `json:"id"`
	Links []Link `json:"links"`
}

type Link struct {
	Tab          string          `json:"tab"`
	Cell         string          `json:"cell"`
	TargetTab    string          `json:"targetTab"`
	TargetCell   string          `json:"targetCell"`
	DatePattern  string          `json:"datePattern"`
	Expected     json.RawMessage `json:"expected"`
	ExpectedHref json.RawMessage `json:"expectedHref"`
	Label        json.RawMessage `json:"label"`
}

type Inspection struct {
	Tab          string             `json:"tab"`
	Cell         string             `json:"cell"`
	SheetID      int64              `json:"sheetId"`
	Value        *api.ExtendedValue `json:"value"`
	Display      string             `json:"display,omitempty"`
	Href         *string            `json:"href"`
	NumberFormat *api.NumberFormat  `json:"numberFormat,omitempty"`
	Runs         int                `json:"runs"`
}

type LinkResult struct {
	Updated int `json:"updated"`
}

func inspect(tab *api.Sheet, l Link) (Inspection, error) {
	r, c, err := position(l.Cell)
	if err != nil {
		return Inspection{}, err
	}
	if tab == nil || tab.Properties == nil {
		return Inspection{}, errors.New("missing tab")
	}
	for _, block := range tab.Data {
		if block == nil || block.StartRow != r || block.StartColumn != c {
			continue
		}
		v := &api.CellData{}
		if len(block.RowData) > 0 && block.RowData[0] != nil {
			if values := block.RowData[0].Values; len(values) > 0 && values[0] != nil {
				v = values[0]
			}
		}
		if v.UserEnteredValue == nil {
			v.UserEnteredValue = &api.ExtendedValue{}
		}
		row := Inspection{
			Tab: l.Tab, Cell: l.Cell, SheetID: tab.Properties.SheetId,
			Value: v.UserEnteredValue, Display: v.FormattedValue, Runs: len(v.TextFormatRuns),
		}
		if v.Hyperlink != "" {
			row.Href = &v.Hyperlink
		}
		if format := v.UserEnteredFormat; format != nil {
			row.NumberFormat = format.NumberFormat
			text := format.TextFormat
			if row.Href == nil && text != nil && text.Link != nil && text.Link.Uri != "" {
				row.Href = &text.Link.Uri
			}
		}
		return row, nil
	}
	return Inspection{}, errors.New("missing range")
}

// When replacing a formula with a label, require an exact placeholder for this destination.
func (l Link) update(id string, row Inspection, dest *api.Sheet) (*api.Request, error) {
	r, c, err := position(l.TargetCell)
	if err != nil || dest == nil || dest.Properties == nil {
		return nil, errors.New("invalid target")
	}
	grid := dest.Properties.GridProperties
	if grid == nil || r >= grid.RowCount || c >= grid.ColumnCount {
		return nil, errors.New("invalid target")
	}
	// Do not discard unknown fields in the caller's expected value. A partial
	// or misspelled expectation must never match an empty cell.
	var href *string
	var expected, actual map[string]any
	value, err := json.Marshal(row.Value)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(l.ExpectedHref, &href) != nil || json.Unmarshal(l.Expected, &expected) != nil ||
		json.Unmarshal(value, &actual) != nil || !reflect.DeepEqual(actual, expected) || !reflect.DeepEqual(row.Href, href) {
		return nil, errors.New("cell changed")
	}
	fragment := fmt.Sprintf("#gid=%d", dest.Properties.SheetId)
	suffix := fragment + "&range=" + l.TargetCell
	uri := "https://docs.google.com/spreadsheets/d/" + id + "/edit" + suffix
	format := &api.CellFormat{TextFormat: &api.TextFormat{Link: &api.Link{Uri: uri}}}
	entry := &api.CellData{UserEnteredFormat: format}
	fields := "userEnteredFormat.textFormat.link"
	if row.Runs > 0 {
		return nil, errors.New("cannot safely override rich text")
	}
	if len(l.Label) > 0 {
		if formula := row.Value.FormulaValue; formula != nil {
			matches := href != nil && (*href == suffix || l.TargetCell == "A1" && *href == fragment)
			if !matches || *formula != fmt.Sprintf(`=HYPERLINK("%s","%s")`, *href, *href) {
				return nil, errors.New("preserve formula or rich text")
			}
		}
		value, numberFormat, err := l.label()
		if err != nil {
			return nil, err
		}
		entry.UserEnteredValue = value
		if numberFormat != nil {
			format.NumberFormat = numberFormat
			fields += ",userEnteredFormat.numberFormat"
		}
		fields += ",userEnteredValue"
	}
	r, c, err = position(l.Cell)
	if err != nil {
		return nil, err
	}
	start := &api.GridCoordinate{SheetId: row.SheetID, RowIndex: r, ColumnIndex: c, ForceSendFields: []string{"SheetId", "RowIndex", "ColumnIndex"}}
	return &api.Request{UpdateCells: &api.UpdateCellsRequest{
		Start: start, Rows: []*api.RowData{{Values: []*api.CellData{entry}}}, Fields: fields,
	}}, nil
}

func (l Link) label() (*api.ExtendedValue, *api.NumberFormat, error) {
	var label any
	if json.Unmarshal(l.Label, &label) == nil {
		switch v := label.(type) {
		case string:
			if v != "" && l.DatePattern == "" {
				return &api.ExtendedValue{StringValue: &v}, nil, nil
			}
		case float64:
			if math.Trunc(v) == v && (l.DatePattern == "ddd dd mmm" || l.DatePattern == "dd mmm") {
				return &api.ExtendedValue{NumberValue: &v}, &api.NumberFormat{Type: "DATE", Pattern: l.DatePattern}, nil
			}
		}
	}
	return nil, nil, errors.New("invalid label or date")
}

const metadata = "properties(sheetId,title,gridProperties(rowCount,columnCount))"
const fields = "sheets(" + metadata + ",data(startRow,startColumn,rowData(values(userEnteredValue,formattedValue,hyperlink,userEnteredFormat(numberFormat,textFormat(link)),textFormatRuns(startIndex,format(link))))))"

func rangesFor(links []Link) ([]string, error) {
	if len(links) < 1 || len(links) > 500 {
		return nil, errors.New("provide 1 to 500 cells")
	}
	seen := map[string]bool{}
	ranges := make([]string, 0, len(links))
	for _, l := range links {
		if l.Tab == "" || len([]rune(l.Tab)) > 100 {
			return nil, errors.New("invalid tab")
		}
		if _, _, err := position(l.Cell); err != nil {
			return nil, err
		}
		key := a1(l.Tab, l.Cell)
		if seen[key] {
			return nil, errors.New("duplicate cell")
		}
		seen[key] = true
		ranges = append(ranges, key)
	}
	if len((url.Values{"fields": {fields}, "ranges": ranges}).Encode()) > 12000 {
		return nil, errors.New("split into smaller batches")
	}
	return ranges, nil
}

type tabs map[string]*api.Sheet

func (t tabs) add(book *api.Spreadsheet) {
	for _, s := range book.Sheets {
		if s != nil && s.Properties != nil {
			t[s.Properties.Title] = s
		}
	}
}

func (c *Client) inspect(ctx context.Context, req Links) ([]Inspection, tabs, error) {
	ranges, err := rangesFor(req.Links)
	if err != nil {
		return nil, nil, err
	}
	if err := c.guard(ctx, req.ID); err != nil {
		return nil, nil, err
	}
	book, err := c.sheets.Get(c.id).Ranges(ranges...).Fields(fields).Context(ctx).Do()
	if err != nil {
		return nil, nil, google.SafeError(ctx, err)
	}
	byTitle := tabs{}
	byTitle.add(book)
	rows := make([]Inspection, len(req.Links))
	for i, l := range req.Links {
		rows[i], err = inspect(byTitle[l.Tab], l)
		if err != nil {
			return nil, nil, err
		}
	}
	return rows, byTitle, nil
}

func (c *Client) InspectLinks(ctx context.Context, req Links) ([]Inspection, error) {
	rows, _, err := c.inspect(ctx, req)
	return rows, err
}

func (c *Client) SetLinks(ctx context.Context, req Links) (LinkResult, error) {
	rows, byTitle, err := c.inspect(ctx, req)
	if err != nil {
		return LinkResult{}, err
	}
	for _, l := range req.Links {
		if byTitle[l.TargetTab] != nil {
			continue
		}
		if err := c.guard(ctx, req.ID); err != nil {
			return LinkResult{}, err
		}
		book, err := c.sheets.Get(c.id).Fields("sheets(" + metadata + ")").Context(ctx).Do()
		if err != nil {
			return LinkResult{}, google.SafeError(ctx, err)
		}
		byTitle.add(book)
		break
	}
	batch := &api.BatchUpdateSpreadsheetRequest{}
	for i, l := range req.Links {
		change, err := l.update(c.id, rows[i], byTitle[l.TargetTab])
		if err != nil {
			return LinkResult{}, err
		}
		batch.Requests = append(batch.Requests, change)
	}
	if err := c.guard(ctx, req.ID); err != nil {
		return LinkResult{}, err
	}
	result, err := c.sheets.BatchUpdate(c.id, batch).Context(ctx).Do()
	if err != nil {
		return LinkResult{}, google.SafeError(ctx, err)
	}
	return LinkResult{Updated: len(result.Replies)}, nil
}
