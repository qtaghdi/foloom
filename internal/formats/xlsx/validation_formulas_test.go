package xlsx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestReadAndEnforceEncodedLiteralValidationWithoutDoubleDecoding(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()
	book, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	const sheetPath = "xl/worksheets/sheet1.xml"
	parts, err := worksheetParts(book.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	const raw = `<dataValidations count="1"><dataValidation sqref="A2" type="list" operator="between" showErrorMessage="true" errorStyle="stop"><formula1>&quot;Ada&apos;s,C &amp;copy;,Literal &amp;apos;,Numeric &amp;#39;&quot;</formula1><formula2>0</formula2></dataValidation></dataValidations>`
	xml := bytes.Replace(parts[sheetPath], []byte("</worksheet>"), []byte(raw+"</worksheet>"), 1)
	data, err := replaceZIPParts(book.Bytes(), map[string][]byte{sheetPath: xml})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Calc literal.xlsx")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.ReadRange("Sheet1", "A2")
	if err != nil || len(first.Validations) != 1 || first.Validations[0].Formula1 != `"Ada's,C &copy;,Literal &apos;,Numeric &#39;"` {
		t.Fatalf("imported dropdown changed literal characters: %+v %v", first.Validations, err)
	}
	apply := func(value string) error {
		_, err := s.Apply(s.Snapshot().Revision, "test", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A2", Value: value}})
		return err
	}
	for _, value := range []string{"Ada&apos;s", "C ©", "Literal '", "Numeric '"} {
		if err := apply(value); !errors.Is(err, ErrDataValidation) {
			t.Fatalf("incorrectly decoded option %q became valid: %v", value, err)
		}
	}
	for _, value := range []string{"Ada's", "C &copy;", "Literal &apos;", "Numeric &#39;"} {
		if err := apply(value); err != nil {
			t.Fatalf("literal option %q was rejected: %v", value, err)
		}
	}
	last, err := s.ReadRange("Sheet1", "A2")
	if err != nil || len(last.Validations) != 1 || first.Validations[0] != last.Validations[0] {
		t.Fatalf("allowed writes changed dropdown metadata: %+v %v", last.Validations, err)
	}
}
