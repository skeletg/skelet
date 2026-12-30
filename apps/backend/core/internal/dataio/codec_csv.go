package dataio

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func init() { registerCodec(csvCodec{}) }

type csvCodec struct{}

func (csvCodec) Format() Format      { return FormatCSV }
func (csvCodec) Label() string       { return "CSV" }
func (csvCodec) Extension() string   { return "csv" }
func (csvCodec) ContentType() string { return "text/csv; charset=utf-8" }

func (csvCodec) Writer(w io.Writer, cols []Field) (RowWriter, error) {
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(names); err != nil {
		return nil, err
	}
	guard := make([]bool, len(cols))
	for i, c := range cols {
		guard[i] = !numericField(c.Type)
	}
	return &csvWriter{cw: cw, cols: names, guard: guard, rec: make([]string, len(names))}, nil
}

type csvWriter struct {
	cw    *csv.Writer
	cols  []string
	guard []bool
	rec   []string
}

func (w *csvWriter) Write(r *Row) error {
	for i, name := range w.cols {
		v := r.values[name]
		if w.guard[i] && needsQuote(v) {
			v = formulaQuote + v
		}
		w.rec[i] = v
	}
	return w.cw.Write(w.rec)
}

// A spreadsheet runs a cell starting with one of these as a formula, so text from shoppers and admins is quoted on the way out and unquoted on the way back in - numeric columns are left alone so a negative amount stays a number
const formulaQuote = "'"

// A value already led by quotes before a formula character gets one more, so the import's single strip is exact
func needsQuote(v string) bool {
	return formulaLike(strings.TrimLeft(v, formulaQuote))
}

func formulaLike(v string) bool {
	return v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0]))
}

func numericField(t FieldType) bool {
	switch t {
	case FieldInteger, FieldNumber, FieldMoney, FieldBool, FieldDate:
		return true
	}
	return false
}

func (w *csvWriter) Close() error {
	w.cw.Flush()
	return w.cw.Error()
}

// Streams rather than ReadAll - a 250k-row import shouldn't sit in memory twice
func (csvCodec) Reader(r io.Reader) (RowReader, error) {
	cr := csv.NewReader(&csvGuard{src: r, line: 1, start: 1})
	cr.FieldsPerRecord = -1 // ragged rows map by header instead of erroring
	cr.TrimLeadingSpace = true
	rec, err := cr.Read()
	if errors.Is(err, io.EOF) { // a wrapping reader (size cap, gzip) can hand back a wrapped EOF, which == would miss and report as a read failure

		return nil, apperr.Invalid("the file is empty")
	}
	if err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	headers := make([]string, len(rec))
	seen := map[string]bool{}
	for i, h := range rec {
		h = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")) // spreadsheet exports lead with a BOM, and a literal one mid-file won't compile
		if h == "" {
			continue
		}
		if seen[h] {
			return nil, apperr.Invalidf("duplicate column %q", h)
		}
		seen[h] = true
		headers[i] = h
	}
	reader := &csvReader{cr: cr, headers: headers, line: 1}
	reader.columns = newColumnSet(reader.Header())
	return reader, nil
}

// Reads the file ahead of the parser and stops it at a field over MaxFieldBytes or a record over MaxImportColumns wide. The
// parser can't be asked to: it buffers a whole record, and every field index in it, before it hands anything back, so by
// the time a row could be measured a line of two hundred million commas has already been held
// It follows quoting the way the parser does - a quoted field runs across commas and line ends, and a doubled quote inside
// one is a quote - and counts what is in a field, not the quotes around it or the line ending after it
type csvGuard struct {
	src io.Reader
	err error

	line  int // the line the next byte is on
	start int // the line the field being read began on
	size  int // bytes in that field so far
	width int // fields before it in the record

	quoted  bool // inside a quoted field
	closing bool // on a quote inside one: the field's end, unless another quote follows
	cr      bool // on a carriage return outside quotes: a line ending, unless something other than a newline follows
}

func (g *csvGuard) Read(p []byte) (int, error) {
	if g.err != nil {
		return 0, g.err
	}
	n, err := g.src.Read(p)
	for _, c := range p[:n] {
		g.step(c)
		if g.size > MaxFieldBytes {
			g.err = apperr.Invalidf("line %d: a field is larger than %d MiB", g.start, MaxFieldBytes>>20)
		}
		if g.err != nil {
			return 0, g.err
		}
	}
	return n, err
}

func (g *csvGuard) step(c byte) {
	if g.closing {
		g.closing = false
		if c == '"' {
			g.size++
			return
		}
		g.quoted = false
	}
	switch {
	case g.quoted:
		if c == '"' {
			g.closing = true
			return
		}
		if c == '\n' {
			g.line++
		}
		g.size++
	case c == '\n':
		g.line++
		g.cr, g.size, g.width, g.start = false, 0, 0, g.line
	case c == '\r':
		if g.cr {
			g.size++
		}
		g.cr = true
	default:
		if g.cr {
			g.cr = false
			g.size++
		}
		switch c {
		case '"':
			g.quoted = true
		case ',':
			g.size, g.start = 0, g.line
			if g.width++; g.width >= MaxImportColumns {
				g.err = apperr.Invalidf("line %d: more than %d columns", g.line, MaxImportColumns)
			}
		default:
			g.size++
		}
	}
}

type csvReader struct {
	cr      *csv.Reader
	headers []string
	columns *columnSet
	line    int
}

func (r *csvReader) Header() []string {
	out := make([]string, 0, len(r.headers))
	for _, h := range r.headers {
		if h != "" {
			out = append(out, h)
		}
	}
	return out
}

// Wholly blank rows are skipped - a trailing newline is not a record
func (r *csvReader) Next() (*Row, error) {
	for {
		rec, err := r.cr.Read()
		if err != nil {
			return nil, err
		}
		r.line++
		// Only what is filled is kept: the file's columns are the same for every row, so the row points at them
		row := NewRow()
		row.Line = r.line
		row.file = r.columns
		for i, h := range r.headers {
			if h == "" || i >= len(rec) {
				continue
			}
			v := strings.TrimSpace(rec[i])
			if rest, ok := strings.CutPrefix(v, formulaQuote); ok && needsQuote(rest) {
				v = rest
			}
			if v != "" {
				row.values[h] = v
			}
		}
		if len(row.values) == 0 {
			continue
		}
		return row, nil
	}
}
