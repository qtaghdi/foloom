package docx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

func TestWriterPrintFieldSafety(t *testing.T) {
	const begin = `<w:r><w:fldChar w:fldCharType="begin"/></w:r>`
	const separate = `<w:r><w:fldChar w:fldCharType="separate"/></w:r>`
	const end = `<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	for _, test := range []struct {
		name    string
		content string
		allowed bool
	}{
		{"simple page", `<w:fldSimple w:instr=" PAGE "><w:r><w:t>3</w:t></w:r></w:fldSimple>`, true},
		{"complex page", begin + `<w:r><w:instrText>NUM</w:instrText></w:r><w:r><w:instrText>PAGES</w:instrText></w:r>` + separate + end, true},
		{"external field", `<w:fldSimple w:instr="INCLUDETEXT"/>`, false},
		{"split external field", begin + `<w:r><w:instrText>DD</w:instrText></w:r><w:r><w:instrText>E</w:instrText></w:r>` + separate + end, false},
		{"unbalanced field", begin + `<w:r><w:instrText>PAGE</w:instrText></w:r>` + separate, false},
		{"subdocument", `<w:subDoc/>`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, file := withDocument(t, bodyXML(`<w:p>`+test.content+`</w:p>`))
			err := validatePrintDocument(fileBytes(t, file))
			if test.allowed && err != nil || !test.allowed && !errors.Is(err, localoffice.ErrUnsafe) {
				t.Fatalf("unexpected PDF preflight: %v", err)
			}
		})
	}
}

func TestWriterPrintPDFWithLibreOffice(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer")
	}
	ctx := context.Background()
	session, source := headerDocument(t)
	initial := mustSnapshot(t, session)
	title, footer, yes := "Layout proof", "", true
	input := headerBatch(initial, 0, HeaderFooterUpdate{Kind: "header", Variant: "default", Text: &title},
		HeaderFooterUpdate{Kind: "footer", Variant: "default", Text: &footer, PageNumber: &yes, TotalPages: &yes})
	if _, err := session.Apply(ctx, input, "human"); err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, source)
	output := filepath.Join(t.TempDir(), "Separate result.pdf")
	if err := ExportPrintPDF(ctx, source, output); err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile(output)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("Writer output failed: %v", err)
	}
	if err := ExportPrintPDF(ctx, source, output); err == nil {
		t.Fatal("an existing destination should not be overwritten")
	}
	if !bytes.Equal(fileBytes(t, source), before) {
		t.Fatal("DOCX source changed during export")
	}
}

func TestWriterPrintPDFKeepsParityBlankPage(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer")
	}
	const paper = `<w:pgSz w:w="12240" w:h="15840"/>`
	_, source := withDocument(t, bodyXML(
		`<w:p><w:pPr><w:sectPr>`+paper+`</w:sectPr></w:pPr><w:r><w:t>First section</w:t></w:r></w:p>`+
			`<w:p><w:r><w:t>Odd section</w:t></w:r></w:p>`+
			`<w:sectPr><w:type w:val="oddPage"/>`+paper+`<w:pgNumType w:start="8"/></w:sectPr>`))
	before := fileBytes(t, source)
	pdf, err := RenderPrintPDF(context.Background(), before)
	if err != nil {
		t.Fatal(err)
	}
	pages := regexp.MustCompile(`/Type[[:space:]]*/Page([[:space:]/>])`)
	if got := len(pages.FindAll(pdf, -1)); got != 3 {
		t.Fatalf("Writer rendered %d pages, want two body pages separated by one blank page", got)
	}
	if !bytes.Equal(fileBytes(t, source), before) {
		t.Fatal("DOCX source changed during export")
	}
}

func TestWriterPrintRespectsDeclaredPartType(t *testing.T) {
	const fileName = "word/typed-resource.bin"
	for _, test := range []struct {
		name, declaration, data string
	}{
		{"typed SVG", `<Default Extension="bin" ContentType="image/svg+xml"/>`, `<svg xmlns="http://www.w3.org/2000/svg"/>`},
		{"typed Word XML", `<Override PartName="/word/typed-resource.bin" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>`,
			`<w:hdr xmlns:w="` + wordNS + `"><w:p><w:subDoc/></w:p></w:hdr>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, source := withDocument(t, bodyXML(`<w:p/>`))
			rewritePackage(t, source, func(part string, data []byte) []byte {
				if part == "[Content_Types].xml" {
					return bytes.Replace(data, []byte("</Types>"), []byte(test.declaration+"</Types>"), 1)
				}
				return data
			}, map[string][]byte{fileName: []byte(test.data)})
			if err := validatePrintDocument(fileBytes(t, source)); !errors.Is(err, localoffice.ErrUnsafe) {
				t.Fatalf("expected typed part rejection, got %v", err)
			}
		})
	}
}
