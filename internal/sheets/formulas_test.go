package sheets

import (
	"testing"

	api "google.golang.org/api/sheets/v4"
)

func TestExtendCount(t *testing.T) {
	source := &api.SheetProperties{Title: "Projects", GridProperties: &api.GridProperties{RowCount: 100, ColumnCount: 9}}
	for _, tc := range []struct {
		formula string
		last    int64
		want    string
	}{
		{`=COUNTA(Projects!E5:E30)`, 32, `=COUNTA(Projects!E5:E32)`},
		{`=COUNTIF('Projects'!G5:G30,"Done")`, 32, `=COUNTIF('Projects'!G5:G32,"Done")`},
		{`=COUNTIFS(Projects!E5:E30,"?*",Projects!G5:G30,"Done")`, 32, `=COUNTIFS(Projects!E5:E32,"?*",Projects!G5:G32,"Done")`},
		{`=COUNTA(Projects!E5:E30)`, 30, ""},
		{`=COUNTA(Projects!E5:E30)`, 29, ""},
		{`=COUNTA(Projects!E5:E30)`, 101, ""},
		{`=COUNTA(Projects!Z5:Z30)`, 32, ""},
		{`=COUNTA(Projects!E5:G30)`, 32, ""},
		{`=COUNTA(Other!E5:E30)`, 32, ""},
		{`=COUNTA(Projects!E30:E5)`, 32, ""},
		{`=COUNTIFS(Projects!E5:E30,"?*",Projects!G6:G30,"Done")`, 32, ""},
		{`=COUNTIFS(Projects!E5:E30,"?*",Other!G5:G30,"Done")`, 32, ""},
		{`=COUNTIF(Projects!G5:G30,A2)`, 32, ""},
		{`=COUNTA(INDIRECT("Projects!E5:E30"))`, 32, ""},
		{`=COUNTA(Projects!E5:E30)+IMPORTDATA("https://example.invalid")`, 32, ""},
		{`=COUNTIF(Projects!E5:E30,"X"&A1&"Y")`, 32, ""},
		{`=IMPORTRANGE("demo","Projects!E5:E30")`, 32, ""},
	} {
		got, err := extendCount(tc.formula, tc.last, false, source)
		if (err == nil) != (tc.want != "") || got != tc.want {
			t.Errorf("%s to %d: got %q, error %v", tc.formula, tc.last, got, err)
		}
	}
}

func TestOpenEndedCount(t *testing.T) {
	source := &api.SheetProperties{Title: "Projects", GridProperties: &api.GridProperties{RowCount: 32, ColumnCount: 7}}
	for _, tc := range []struct {
		formula string
		last    int64
		want    string
	}{
		{`=COUNTA(Projects!E5:E32)`, 0, `=COUNTA(Projects!E5:E)`},
		{`=COUNTIFS(Projects!E5:E32,"?*",Projects!G5:G32,"Done")`, 0, `=COUNTIFS(Projects!E5:E,"?*",Projects!G5:G,"Done")`},
		{`=COUNTA(Projects!E5:E32)`, 32, ""},
		{`=COUNTA(Projects!E5:E33)`, 0, ""},
		{`=COUNTA(Projects!E5:E)`, 0, ""},
		{`=COUNTA(Other!E5:E32)`, 0, ""},
		{`=COUNTA(Projects!E5:E32)+NOW()`, 0, ""},
		{`=COUNTIFS(Projects!E5:E32,"?*",Projects!G5:G31,"Done")`, 0, ""},
	} {
		got, err := extendCount(tc.formula, tc.last, true, source)
		if (err == nil) != (tc.want != "") || got != tc.want {
			t.Errorf("%s: got %q, error %v", tc.formula, got, err)
		}
	}
}
