package dataio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func acceptAll(context.Context, *Row) (Outcome, error) { return OutcomeCreated, nil }

// sku and then enough attr: columns to make the header n wide - all of them columns the test resource knows
func wideHeader(n int) string {
	cols := make([]string, n)
	cols[0] = "sku"
	for i := 1; i < n; i++ {
		cols[i] = fmt.Sprintf("attr:c%d", i)
	}
	return strings.Join(cols, ",")
}

func TestImportRefusesMoreThanTheColumnLimit(t *testing.T) {
	reg := newTestRegistry(t, testResource(acceptAll))
	jsonRow := func(sku string, from, to int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `{"sku":%q`, sku)
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, `,"attr:c%d":"v"`, i)
		}
		return b.String() + "}\n"
	}
	for name, tc := range map[string]struct {
		format Format
		body   string
	}{
		"a csv header one over":         {FormatCSV, wideHeader(MaxImportColumns+1) + "\nA\n"},
		"a csv row wider than that":     {FormatCSV, "sku,name\nA,x\nB" + strings.Repeat(",", MaxImportColumns) + "\n"},
		"a jsonl object one over":       {FormatJSONL, jsonRow("A", 1, MaxImportColumns+1)},
		"jsonl rows that add up to one": {FormatJSONL, jsonRow("A", 1, MaxImportColumns) + jsonRow("B", MaxImportColumns, MaxImportColumns+1)},
	} {
		_, err := runImport(t, reg, tc.format, tc.body)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("more than %d columns", MaxImportColumns)) {
			t.Errorf("%s: err = %v, want a refusal naming the %d-column limit", name, err, MaxImportColumns)
		}
	}

	for name, tc := range map[string]struct {
		format Format
		body   string
	}{
		"csv":   {FormatCSV, wideHeader(MaxImportColumns) + "\nA" + strings.Repeat(",v", MaxImportColumns-1) + "\n"},
		"jsonl": {FormatJSONL, jsonRow("A", 1, MaxImportColumns)},
	} {
		res, err := runImport(t, reg, tc.format, tc.body)
		if err != nil || res.Created != 1 {
			t.Errorf("%s exactly at the limit: %+v, err %v", name, res, err)
		}
	}
}

// How much of a file was asked for
type meteredReader struct {
	r    io.Reader
	read int
	at   func(read int)
}

func (m *meteredReader) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.read += n
	if m.at != nil {
		m.at(m.read)
	}
	return n, err
}

func TestImportRefusesAnOversizedFieldByLine(t *testing.T) {
	reg := newTestRegistry(t, testResource(acceptAll))
	big := strings.Repeat("x", MaxFieldBytes+1)
	for name, tc := range map[string]struct {
		body string
		line string
	}{
		"a plain field":                  {"sku,name\nA,ok\nB," + big + "\nC,ok\n", "line 3"},
		"a quoted field":                 {"sku,name\nA,ok\nB,\"" + big + "\"\n", "line 3"},
		"a quoted field over many lines": {"sku,name\nA,\"" + strings.Repeat("line\n", MaxFieldBytes/5+1) + "\"\n", "line 2"},
		"quotes inside quotes":           {"sku,name\nA,\"" + strings.Repeat(`""`, MaxFieldBytes+1) + "\"\n", "line 2"},
		"a line of carriage returns":     {"sku,name\nA," + strings.Repeat("\r", MaxFieldBytes+2) + "\n", "line 2"},
		"the header":                     {"sku," + big + "\nA,ok\n", "line 1"},
	} {
		_, err := runImport(t, reg, FormatCSV, tc.body)
		if err == nil || !strings.Contains(err.Error(), tc.line+": a field is larger than") {
			t.Errorf("%s: err = %.120v, want a refusal naming %s", name, err, tc.line)
		}
	}

	// At the limit, however it is written: the quotes around a field and the line ending after it aren't part of it
	fits := strings.Repeat("x", MaxFieldBytes)
	for name, body := range map[string]string{
		"plain":       "sku,name\nA," + fits + "\n",
		"quoted":      "sku,name\nA,\"" + fits + "\"\n",
		"crlf":        "sku,name\r\nA," + fits + "\r\n",
		"quoted crlf": "sku,name\r\nA,\"" + fits + "\"\r\n",
		"last line":   "sku,name\nA," + fits,
	} {
		if res, err := runImport(t, reg, FormatCSV, body); err != nil || res.Created != 1 {
			t.Errorf("a field exactly at the limit, %s: %+v, err %.120v", name, res, err)
		}
	}
}

// The parser buffers a whole record before handing it over, so the refusal has to come before the field has been read
func TestAnOversizedFieldIsNotReadToItsEnd(t *testing.T) {
	reg := newTestRegistry(t, testResource(acceptAll))
	for name, field := range map[string]string{
		"one long field":         strings.Repeat("x", 48<<20),
		"one row of empty cells": strings.Repeat(",", 48<<20),
	} {
		src := &meteredReader{r: strings.NewReader("sku,name\nA," + field + "\n")}
		_, err := reg.Import(context.Background(), Run{Resource: "widgets", Format: FormatCSV}, src)
		if err == nil {
			t.Fatalf("%s: imported", name)
		}
		if src.read > 2*MaxFieldBytes {
			t.Errorf("%s: read %d bytes of it before refusing, want it stopped near the %d limit", name, src.read, MaxFieldBytes)
		}
	}
}

func TestImportRefusesMoreThanTheCellLimit(t *testing.T) {
	was := importCellLimit
	importCellLimit = 40
	t.Cleanup(func() { importCellLimit = was })
	reg := newTestRegistry(t, testResource(acceptAll))

	rows := func(n int) string { return "sku,name,price,active\n" + strings.Repeat("A,x,1,\n", n) }
	jsonRows := func(n int) string { return strings.Repeat(`{"sku":"A","name":"x","price":1,"active":""}`+"\n", n) }
	for name, tc := range map[string]struct {
		format Format
		body   func(int) string
	}{"csv": {FormatCSV, rows}, "jsonl": {FormatJSONL, jsonRows}} {
		// three filled cells a row: the empty one costs nothing against the limit
		if res, err := runImport(t, reg, tc.format, tc.body(13)); err != nil || res.Created != 13 {
			t.Errorf("%s, 39 filled cells: %+v, err %v", name, res, err)
		}
		_, err := runImport(t, reg, tc.format, tc.body(14))
		if err == nil || !strings.Contains(err.Error(), "more than 40 filled cells") || !strings.Contains(err.Error(), "split the file") {
			t.Errorf("%s, 42 filled cells: err = %v, want a refusal saying to split the file", name, err)
		}
	}
}

func TestImportStopsReadingWhenItsContextEnds(t *testing.T) {
	reg := newTestRegistry(t, testResource(func(context.Context, *Row) (Outcome, error) {
		t.Error("a row was applied after the run was cancelled")
		return OutcomeCreated, nil
	}))
	body := "sku,name\n" + strings.Repeat("A,x\n", 200_000)
	ctx, cancel := context.WithCancel(context.Background())
	src := &meteredReader{r: strings.NewReader(body), at: func(read int) {
		if read > 16<<10 {
			cancel()
		}
	}}
	_, err := reg.Import(ctx, Run{Resource: "widgets", Format: FormatCSV}, src)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
	if src.read > len(body)/4 {
		t.Errorf("read %d of %d bytes after being cancelled at 16 KiB", src.read, len(body))
	}
}

func TestImportReportsFiftyUnknownColumnsAndCountsTheRest(t *testing.T) {
	reg := newTestRegistry(t, testResource(acceptAll))
	cols := []string{"sku"}
	for i := range 120 {
		cols = append(cols, fmt.Sprintf("mystery%d", i))
	}
	res, err := runImport(t, reg, FormatCSV, strings.Join(cols, ",")+"\nA\n")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(res.Warnings) != maxColumnWarnings+1 {
		t.Fatalf("%d warnings, want %d and one line for the rest", len(res.Warnings), maxColumnWarnings)
	}
	if last := res.Warnings[maxColumnWarnings]; !strings.Contains(last, "70 more") {
		t.Errorf("last warning = %q, want it to count the 70 left out", last)
	}

	// A column name is the uploader's text, and a megabyte of it is not a warning anyone reads
	res, err = runImport(t, reg, FormatCSV, "sku,"+strings.Repeat("n", 100_000)+"\nA\n")
	if err != nil || len(res.Warnings) != 1 {
		t.Fatalf("a long column name: %d warnings, err %v", len(res.Warnings), err)
	}
	if len(res.Warnings[0]) > 1000 {
		t.Errorf("the warning carries %d bytes of column name", len(res.Warnings[0]))
	}
}

// A row used to carry two map entries for every column of the file, filled or not - 250,000 short rows under a 500-column
// header came to a quarter of a billion of them
func TestACSVRowHoldsOnlyItsFilledCells(t *testing.T) {
	rr, err := csvCodec{}.Reader(strings.NewReader(wideHeader(MaxImportColumns) + "\nA,,red\nB\n"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := rr.Next()
	if err != nil {
		t.Fatal(err)
	}
	second, err := rr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if held := len(first.values) + len(first.present); held != 2 {
		t.Errorf("a row with two filled cells holds %d entries", held)
	}
	if held := len(second.values) + len(second.present); held != 1 {
		t.Errorf("a short row with one filled cell holds %d entries", held)
	}
	if first.file == nil || first.file != second.file {
		t.Error("the rows don't share one column set")
	}

	// And an importer still can't tell the difference: an empty cell is a column the file has, with nothing in it
	for _, row := range []*Row{first, second} {
		if !row.Column("attr:c1") || !row.Column("attr:c499") || row.Column("attr:c500") || row.Column("name") {
			t.Errorf("line %d: Column no longer answers for the file", row.Line)
		}
		if row.Has("attr:c1") || row.Str("attr:c1") != "" || row.Raw("attr:c499") != "" {
			t.Errorf("line %d: an empty cell reads as filled", row.Line)
		}
		if n := len(row.Names()); n != MaxImportColumns {
			t.Errorf("line %d: Names lists %d columns, want all %d", row.Line, n, MaxImportColumns)
		}
		if n := len(row.WithPrefix("attr:")); n != MaxImportColumns-1 {
			t.Errorf("line %d: WithPrefix finds %d of the attr: columns, want %d", row.Line, n, MaxImportColumns-1)
		}
	}
	if first.Str("attr:c2") != "red" || first.Str("sku") != "A" || second.Str("sku") != "B" {
		t.Error("the filled cells were lost")
	}
}

func TestAnAliasColumnIsStillAColumnWhenItsCellIsEmpty(t *testing.T) {
	type seen struct {
		column bool
		name   string
		alias  bool
	}
	rows := map[string]seen{}
	res := testResource(func(_ context.Context, r *Row) (Outcome, error) {
		rows[r.Str("sku")] = seen{r.Column("name"), r.Str("name"), r.Column("title")}
		return OutcomeCreated, nil
	})
	res.Fields[1].Aliases = []string{"title", "label"}

	if _, err := runImport(t, newTestRegistry(t, res), FormatCSV, "sku,title\nA,legacy\nB,\n"); err != nil {
		t.Fatal(err)
	}
	if rows["A"] != (seen{true, "legacy", false}) || rows["B"] != (seen{true, "", false}) {
		t.Errorf("alias only: %+v", rows)
	}

	// The file's own canonical column wins, as before, and the alias beside it is left where it is
	clear(rows)
	if _, err := runImport(t, newTestRegistry(t, res), FormatCSV, "sku,title,name\nA,legacy,current\n"); err != nil {
		t.Fatal(err)
	}
	if rows["A"] != (seen{true, "current", true}) {
		t.Errorf("alias beside its column: %+v", rows["A"])
	}

	// Two aliases of one column settle the same way every run, where map order used to decide
	for range 20 {
		clear(rows)
		if _, err := runImport(t, newTestRegistry(t, res), FormatCSV, "sku,title,label\nA,from-title,from-label\n"); err != nil {
			t.Fatal(err)
		}
		if rows["A"].name != "from-label" {
			t.Fatalf("two aliases: name = %q, want the first by name every time", rows["A"].name)
		}
	}
}
