package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestExternalDataWorkbookIsReadOnly(t *testing.T) {
	tests := []struct {
		name, part, content, contentType string
	}{
		{
			"connections", "xl/connections.xml",
			`<connections xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><connection id="1" name="Synthetic source" type="1"/></connections>`,
			"application/vnd.openxmlformats-officedocument.spreadsheetml.connections+xml",
		},
		{
			"query table", "xl/queryTables/queryTable1.xml",
			`<queryTable xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" name="SyntheticQuery" connectionId="1"/>`,
			"application/vnd.openxmlformats-officedocument.spreadsheetml.queryTable+xml",
		},
		{"Power Query", "customXml/item1.xml", `<p:DataMashup xmlns:p="http://schemas.microsoft.com/DataMashup">AA==</p:DataMashup>`, ""},
		{"data model by content type", "xl/other/storage.data", "Synthetic model marker", "application/vnd.openxmlformats-officedocument.model+data"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path, original := externalDataFixture(t, test.part, test.content, test.contentType)
			inspection, err := Inspect(path)
			if err != nil || !slices.ContainsFunc(inspection.Warnings, isExternalDataWarning) {
				t.Fatalf("inspection does not describe its write limitation: %v %+v", err, inspection.Warnings)
			}
			session, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			initial := session.Snapshot()
			if !slices.ContainsFunc(initial.Warnings, isExternalDataWarning) || initial.CanUndo || initial.CanRedo {
				t.Fatalf("unexpected snapshot: %+v", initial)
			}
			_, err = session.Apply(initial.Revision, "qa", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: "modified"}})
			if !errors.Is(err, ErrExternalDataReadOnly) {
				t.Fatalf("expected a read-only result, got %v", err)
			}
			if _, err := session.RestoreHistory(initial.Revision, "qa", "undo"); !errors.Is(err, ErrExternalDataReadOnly) {
				t.Fatalf("history write should also be blocked, got %v", err)
			}
			if current := session.Snapshot(); current.Revision != initial.Revision || current.CanUndo || current.CanRedo {
				t.Fatalf("rejected save changed revision or history: %+v", current)
			}
			persisted, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(persisted, original) {
				t.Fatal("original workbook and external-data parts changed")
			}
		})
	}
}

func TestUnrelatedCustomXMLRemainsEditable(t *testing.T) {
	path, _ := externalDataFixture(t, "customXml/item1.xml", `<metadata xmlns="urn:example:report">notes</metadata>`, "")
	session, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	initial := session.Snapshot()
	if slices.ContainsFunc(initial.Warnings, isExternalDataWarning) {
		t.Fatalf("generic custom XML is not Power Query: %+v", initial.Warnings)
	}
	if _, err := session.Apply(initial.Revision, "qa", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: "modified"}}); err != nil {
		t.Fatalf("a generic custom XML part blocked an edit: %v", err)
	}
}

func isExternalDataWarning(warning FeatureWarning) bool {
	return warning.Feature == externalDataFeature
}

func externalDataFixture(t *testing.T, name, value, contentType string) (string, []byte) {
	t.Helper()
	workbook := excelize.NewFile()
	defer workbook.Close()
	content, err := workbook.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(content.Bytes()), int64(content.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var result bytes.Buffer
	output := zip.NewWriter(&result)
	for _, part := range archive.File {
		if part.Name == "[Content_Types].xml" && contentType != "" {
			types, readErr := fs.ReadFile(archive, part.Name)
			if readErr != nil {
				t.Fatal(readErr)
			}
			override := `<Override PartName="/` + name + `" ContentType="` + contentType + `"/>`
			entry, writeErr := output.Create(part.Name)
			if writeErr != nil {
				t.Fatal(writeErr)
			}
			if _, err := entry.Write([]byte(strings.Replace(string(types), "</Types>", override+"</Types>", 1))); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := output.Copy(part); err != nil {
			t.Fatal(err)
		}
	}
	part, err := output.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(value)); err != nil {
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "external-data-fixture.xlsx")
	if err := os.WriteFile(path, result.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, result.Bytes()
}
