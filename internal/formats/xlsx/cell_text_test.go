package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestLiteralCellTextSaveAndReopen(t *testing.T) {
	const sheet = "Sheet1"
	path := filepath.Join(t.TempDir(), "literal-text.xlsx")
	source := excelize.NewFile()
	style, err := source.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	// Excelize currently accepts ordinary strings in their stored form.
	// These cells represent existing, correctly encoded SpreadsheetML.
	for _, err := range []error{
		source.SetCellStr(sheet, "A1", "_x0042_"),
		source.SetCellStr(sheet, "B1", "_x005F_x0041_"),
		source.SetCellStr(sheet, "I1", "_X0041_"),
		source.SetCellStr(sheet, "I2", "keep"),
		source.SetCellStyle(sheet, "A2", "A2", style),
		source.SaveAs(path),
		source.Close(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	readBytes := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := readBytes()
	session, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	check := func(s *Session, want []string) {
		t.Helper()
		view, err := s.ReadRange(sheet, "A1:I2")
		if err != nil {
			t.Fatal(err)
		}
		if view.Rows[0][0].Value != "B" || view.Rows[0][1].Value != "_x0041_" {
			t.Fatal("imported real escape and imported literal no longer decode independently")
		}
		for col, expected := range want {
			if got := view.Rows[1][col].Value; got != expected {
				t.Fatalf("%s text differs (first 90 bytes): %.90q != %.90q; lengths %d and %d", view.Rows[1][col].Address, got, expected, len(got), len(expected))
			}
		}
		if view.Rows[1][8].Value != "keep" {
			t.Fatal("unrelated neighboring text changed")
		}
	}

	long := strings.Repeat("🙂", (excelize.TotalCellChars-7)/2) + "_x0041_"
	samples := []string{"_x0041_", "_x00aF__x0042_", "_x005F_", "_X0041_", "_x005F_x0041_", " _x000A_\t", long}
	check(session, []string{""})
	inputs := make([]CellInput, len(samples)-1)
	for index, sample := range samples[1:] {
		inputs[index].Value = sample
	}
	revision, err := session.Apply(1, "human", []Operation{
		{Type: "set_cell", Sheet: sheet, Cell: "A2", Value: samples[0]},
		{Type: "paste_range", Sheet: sheet, Range: "B2:G2", Cells: [][]CellInput{inputs}},
	})
	if err != nil || revision.Revision != 2 {
		t.Fatalf("write = revision %d, err %v", revision.Revision, err)
	}
	check(session, samples)
	after := readBytes()
	oldParts, newParts := readLiteralTextPackage(t, before), readLiteralTextPackage(t, after)
	if len(oldParts) != len(newParts) {
		t.Fatal("literal edits changed the part inventory")
	}
	const worksheet = "xl/worksheets/sheet1.xml"
	for name, part := range oldParts {
		if name != worksheet && !bytes.Equal(part, newParts[name]) {
			t.Fatalf("literal edits changed unrelated part %s", name)
		}
	}
	if !bytes.Contains(newParts[worksheet], []byte(`<t>_x005F_x0041_</t>`)) ||
		!bytes.Contains(newParts[worksheet], []byte(`<c r="A2" s="`)) {
		t.Fatal("worksheet did not persist the escaped value as text and preserve cell styling")
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	check(reopened, samples)
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := session.RestoreHistory(2, "human", "undo"); err != nil || !bytes.Equal(readBytes(), before) {
		t.Fatalf("undo did not restore exact input bytes: %v", err)
	}
	check(session, []string{""})
	if _, err := session.RestoreHistory(3, "human", "redo"); err != nil || !bytes.Equal(readBytes(), after) {
		t.Fatalf("redo did not restore exact output bytes: %v", err)
	}
	check(session, samples)
}

func readLiteralTextPackage(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := make(map[string][]byte, len(archive.File))
	for _, part := range archive.File {
		reader, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		_ = reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Name] = content
	}
	return parts
}
