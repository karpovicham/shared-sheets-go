package connector

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	api "google.golang.org/api/sheets/v4"

	"shared-sheets-go/internal/config"
	"shared-sheets-go/internal/credentials"
	"shared-sheets-go/internal/google"
	"shared-sheets-go/internal/sheets"
)

const totalFormula = `=COUNTA(Projects!E5:E30)`
const doneFormula = `=COUNTIFS(Projects!E5:E30,"?*",Projects!G5:G30,"Done")`

type formulaTransport struct {
	*fake
	batch *api.BatchUpdateSpreadsheetRequest
}

func (f *formulaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "sheets.googleapis.com" {
		return f.fake.RoundTrip(req)
	}
	var body string
	switch {
	case req.Method == http.MethodPost:
		if f.batch != nil || !strings.HasSuffix(req.URL.Path, "/demo:batchUpdate") {
			f.t.Error("unexpected write")
		}
		f.batch = new(api.BatchUpdateSpreadsheetRequest)
		if err := json.NewDecoder(req.Body).Decode(f.batch); err != nil {
			return nil, err
		}
		body = `{"replies":[{},{}]}`
	case req.Method != http.MethodGet:
		f.t.Error("unexpected method")
	case len(req.URL.Query()["ranges"]) == 0:
		body = `{"sheets":[{"properties":{"title":"Projects","gridProperties":{"rowCount":100,"columnCount":9}}}]}`
	default:
		if f.move {
			delete(f.meta, "parents")
		}
		body = `{"sheets":[{"properties":{"title":"Dashboard","sheetId":0},"data":[
   {"startRow":9,"startColumn":1,"rowData":[{"values":[{"userEnteredValue":{"formulaValue":"=COUNTA(Projects!E5:E30)"}}]}]},
   {"startRow":9,"startColumn":2,"rowData":[{"values":[{"userEnteredValue":{"formulaValue":"=COUNTIFS(Projects!E5:E30,\"?*\",Projects!G5:G30,\"Done\")"}}]}]}
  ]}]}`
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestFormulaTool(t *testing.T) {
	f := &formulaTransport{fake: mock(t)}
	provider := &fakeProvider{data: credentials.Data{IDs: []string{"demo"}, Refresh: "saved"}}
	c := New(t.Context(), config.DefaultConfig("folder"), provider)
	c.http = google.NewClient(f, c.timing.GoogleRequest)
	cs := testMCPClient(t, c)
	req := sheets.ExtendRequest{ID: "demo", Tab: "Dashboard", SourceTab: "Projects", LastRow: 32, Cells: []sheets.FormulaCell{
		{Cell: "B10", ExpectedFormula: totalFormula}, {Cell: "C10", ExpectedFormula: doneFormula},
	}}
	call := func(wantError bool) sheets.ExtendResult {
		t.Helper()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "extend_formula_ranges", Arguments: req})
		if err != nil {
			t.Fatalf("unexpected result %+v, %v", res, err)
		}
		var out sheets.ExtendResult
		text := res.Content[0].(*mcp.TextContent).Text
		if res.IsError != wantError {
			t.Fatalf("unexpected tool response %s", text)
		}
		if !wantError {
			if err := json.Unmarshal([]byte(text), &out); err != nil {
				t.Fatal(err)
			}
		} else if f.batch != nil {
			t.Fatal("rejected operation sent a write")
		}
		return out
	}
	req.OpenEnded = true
	call(true)
	req.LastRow = 0
	open := call(false)
	if open.Applied || f.batch != nil || len(open.Changes) != 2 || open.Changes[1].After != `=COUNTIFS(Projects!E5:E,"?*",Projects!G5:G,"Done")` {
		t.Fatal("invalid open preview")
	}
	req.OpenEnded = false
	call(true)
	req.LastRow = 32
	preview := call(false)
	if preview.Applied || len(preview.Changes) != 2 || f.batch != nil {
		t.Fatal("preview was not read-only")
	}
	req.Apply = true
	req.ID = "other"
	call(true)
	req.ID = "demo"
	req.Cells[1].ExpectedFormula = "=COUNTA(Projects!E5:E29)"
	call(true)
	req.Cells[1].ExpectedFormula = doneFormula
	req.Cells[1].Cell = "B10"
	call(true)
	req.Cells[1].Cell = "C10"
	f.move = true
	call(true)
	f.move = false
	f.meta["parents"] = []string{"folder"}
	f.meta["trashed"] = true
	call(true)
	f.meta["trashed"] = false
	result := call(false)
	if !result.Applied || f.batch == nil || len(f.batch.Requests) != 2 || len(provider.modes) != 1 {
		t.Fatal("expected one approved batch")
	}
	for i, want := range []string{`=COUNTA(Projects!E5:E32)`, `=COUNTIFS(Projects!E5:E32,"?*",Projects!G5:G32,"Done")`} {
		u := f.batch.Requests[i].UpdateCells
		if u.Fields != "userEnteredValue" || u.Start.SheetId != 0 || u.Start.RowIndex != 9 || u.Start.ColumnIndex != int64(i+1) || u.Range != nil || len(u.Rows) != 1 || len(u.Rows[0].Values) != 1 {
			t.Fatal("write exceeded requested cells")
		}
		v := u.Rows[0].Values[0].UserEnteredValue
		if v.FormulaValue == nil || *v.FormulaValue != want || preview.Changes[i].After != want {
			t.Fatal("wrong native formula")
		}
	}
}
