package sheets

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	api "google.golang.org/api/sheets/v4"

	"shared-sheets-go/internal/google"
)

type FormulaCell struct {
	Cell            string `json:"cell"`
	ExpectedFormula string `json:"expectedFormula"`
}

type ExtendRequest struct {
	ID        string        `json:"id"`
	Tab       string        `json:"tab"`
	SourceTab string        `json:"sourceTab"`
	Cells     []FormulaCell `json:"cells"`
	LastRow   int64         `json:"lastRow,omitempty"`
	OpenEnded bool          `json:"openEnded,omitempty"`
	Apply     bool          `json:"apply,omitempty"`
}

type FormulaChange struct {
	Cell   string `json:"cell"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type ExtendResult struct {
	Applied bool            `json:"applied"`
	Changes []FormulaChange `json:"changes"`
}

// Only accept complete count expressions with plain text criteria. Neither
// criteria nor tab names can contain commas, so arguments split unambiguously.
var (
	countFormula   = regexp.MustCompile(`^=(COUNTA|COUNTIF|COUNTIFS)\(([^()]+)\)$`)
	countRange     = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]{0,99}|'[A-Za-z0-9_ -]{1,100}')!([A-Z]{1,3}[1-9][0-9]{0,6}):([A-Z]{1,3}[1-9][0-9]{0,6})$`)
	textCriterion  = regexp.MustCompile(`^"[A-Za-z0-9 _?*.-]{1,100}"$`)
	errUnsupported = errors.New("expected a simple cross-tab COUNTA, COUNTIF or two-condition COUNTIFS formula")
)

// extendCount generates the replacement from the stored formula. Only the
// last row numbers can change, and paired ranges must stay aligned.
func extendCount(formula string, last int64, openEnded bool, source *api.SheetProperties) (string, error) {
	if openEnded && last != 0 || !openEnded && last < 2 {
		return "", errors.New("choose either lastRow or openEnded=true")
	}
	suffix := ""
	if !openEnded {
		suffix = strconv.FormatInt(last, 10)
	}
	m := countFormula.FindStringSubmatch(formula)
	if m == nil {
		return "", errUnsupported
	}
	args := strings.Split(m[2], ",")
	if len(args) != map[string]int{"COUNTA": 1, "COUNTIF": 2, "COUNTIFS": 4}[m[1]] {
		return "", errUnsupported
	}
	var firstRow, lastRow int64
	for i, arg := range args {
		if i%2 == 1 {
			if !textCriterion.MatchString(arg) {
				return "", errUnsupported
			}
			continue
		}
		ref := countRange.FindStringSubmatch(arg)
		if ref == nil || strings.Trim(ref[1], "'") != source.Title {
			return "", errUnsupported
		}
		first, col, _ := position(ref[2])
		end, endCol, _ := position(ref[3])
		if first > end || col != endCol || (i > 0 && (first != firstRow || end != lastRow)) {
			return "", errUnsupported
		}
		if source.GridProperties == nil || col >= source.GridProperties.ColumnCount || end >= source.GridProperties.RowCount || (!openEnded && (last > source.GridProperties.RowCount || last <= end+1)) {
			return "", errors.New("lastRow must extend the existing range within the source grid")
		}
		firstRow, lastRow = first, end
		args[i] = ref[1] + "!" + ref[2] + ":" + strings.TrimRight(ref[3], "0123456789") + suffix
	}
	return "=" + m[1] + "(" + strings.Join(args, ",") + ")", nil
}

func (c *Client) ExtendFormulaRanges(ctx context.Context, req ExtendRequest) (ExtendResult, error) {
	if len(req.Cells) < 1 || len(req.Cells) > 20 || req.SourceTab == "" || strings.EqualFold(req.Tab, req.SourceTab) {
		return ExtendResult{}, errors.New("specify 1 to 20 cells and a distinct source tab")
	}
	links := make([]Link, len(req.Cells))
	for i, cell := range req.Cells {
		links[i] = Link{Tab: req.Tab, Cell: cell.Cell}
	}
	if err := c.guard(ctx, req.ID); err != nil {
		return ExtendResult{}, err
	}
	// A ranges-filtered read of the target cells may omit the source tab.
	book, err := c.sheets.Get(c.id).Fields("sheets(" + metadata + ")").Context(ctx).Do()
	if err != nil {
		return ExtendResult{}, google.SafeError(ctx, err)
	}
	byTitle := tabs{}
	byTitle.add(book)
	source := byTitle[req.SourceTab]
	if source == nil {
		return ExtendResult{}, errors.New("source tab not found")
	}
	rows, _, err := c.inspect(ctx, Links{ID: req.ID, Links: links})
	if err != nil {
		return ExtendResult{}, err
	}
	var result ExtendResult
	batch := &api.BatchUpdateSpreadsheetRequest{}
	for i, row := range rows {
		old := row.Value.FormulaValue
		if old == nil || *old != req.Cells[i].ExpectedFormula || row.Href != nil || row.Runs != 0 {
			return ExtendResult{}, fmt.Errorf("%s changed or is not a plain formula", row.Cell)
		}
		next, err := extendCount(*old, req.LastRow, req.OpenEnded, source.Properties)
		if err != nil {
			return ExtendResult{}, fmt.Errorf("%s: %w", row.Cell, err)
		}
		result.Changes = append(result.Changes, FormulaChange{Cell: row.Cell, Before: *old, After: next})
		if !req.Apply {
			continue
		}
		r, col, _ := position(row.Cell)
		value := &api.CellData{UserEnteredValue: &api.ExtendedValue{FormulaValue: &next}}
		batch.Requests = append(batch.Requests, &api.Request{UpdateCells: &api.UpdateCellsRequest{
			Start: &api.GridCoordinate{SheetId: row.SheetID, RowIndex: r, ColumnIndex: col, ForceSendFields: []string{"SheetId", "RowIndex", "ColumnIndex"}},
			Rows:  []*api.RowData{{Values: []*api.CellData{value}}}, Fields: "userEnteredValue",
		}})
	}
	if !req.Apply {
		return result, nil
	}
	if err := c.guard(ctx, req.ID); err != nil {
		return ExtendResult{}, err
	}
	if _, err := c.sheets.BatchUpdate(c.id, batch).Context(ctx).Do(); err != nil {
		return ExtendResult{}, google.SafeError(ctx, err)
	}
	result.Applied = true
	return result, nil
}
