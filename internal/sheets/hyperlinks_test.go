package sheets

import (
	"encoding/json"
	"testing"

	api "google.golang.org/api/sheets/v4"
)

func TestLinkGuards(t *testing.T) {
	destination := &api.Sheet{Properties: &api.SheetProperties{SheetId: 7, GridProperties: &api.GridProperties{RowCount: 10, ColumnCount: 3}}}
	formula := "=A2"
	for _, test := range []struct {
		name     string
		value    *api.ExtendedValue
		expected string
		runs     int
		allow    bool
	}{
		{"replace empty cell", &api.ExtendedValue{}, "{}", 0, true},
		{"unknown expectation", &api.ExtendedValue{}, `{"typo":"lost"}`, 0, false},
		{"preserve formula", &api.ExtendedValue{FormulaValue: &formula}, `{"formulaValue":"=A2"}`, 0, false},
		{"preserve single formatting run", &api.ExtendedValue{}, "{}", 1, false},
		{"preserve rich text", &api.ExtendedValue{}, "{}", 2, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			link := Link{Cell: "A1", TargetCell: "B2", Expected: json.RawMessage(test.expected), ExpectedHref: json.RawMessage("null"), Label: json.RawMessage(`"Go"`)}
			req, err := link.update("demo", Inspection{Value: test.value, Runs: test.runs}, destination)
			if (err == nil) != test.allow {
				t.Fatalf("allow %v: %v", test.allow, err)
			}
			if test.allow && req.UpdateCells.Start.SheetId != 0 {
				t.Fatal("wrong origin sheet")
			}
		})
	}
}

func TestFolderValidation(t *testing.T) {
	for _, id := range []string{"", "root", "YOUR_DRIVE_FOLDER_ID", "https://example.test", "a b", "a/b"} {
		if ValidFolder(id) {
			t.Errorf("accepted folder %q", id)
		}
	}
}
