package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

// RenderPrintPDF lays out committed DOCX bytes using Writer in a temporary
// workspace. The editor keeps its own editable document and preview.
func RenderPrintPDF(ctx context.Context, content []byte) ([]byte, error) {
	if err := validatePrintDocument(content); err != nil {
		return nil, err
	}
	return localoffice.RenderPDF(ctx, content, ".docx", "writer_pdf_Export")
}

func validatePrintDocument(content []byte) error {
	document, err := loadPackage(content)
	if err != nil {
		return localoffice.ErrUnsafe
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return localoffice.ErrUnsafe
	}
	if err := localoffice.ValidateStaticPackage(archive); err != nil {
		return err
	}
	for _, part := range document.parts {
		switch strings.ToLower(filepath.Ext(part.header.Name)) {
		case ".svg", ".svgz":
			return localoffice.ErrUnsafe
		case ".xml", ".vml":
			root, err := parseXML(part.data)
			if err != nil || !printableDocumentFields(root) {
				return localoffice.ErrUnsafe
			}
		}
	}
	return nil
}

type printField struct {
	instruction string
	separated   bool
}

func printableDocumentFields(root *node) bool {
	var fields []printField
	var walk func(*node) bool
	walk = func(n *node) bool {
		if n.name.Space == "urn:schemas-microsoft-com:vml" && n.name.Local == "imagedata" {
			for _, attr := range n.attrs {
				if (attr.Name.Local == "src" || attr.Name.Local == "href") && attr.Value != "" {
					return false
				}
			}
		}
		if n.name.Space == wordNS || n.name.Space == "http://purl.oclc.org/ooxml/wordprocessingml/main" {
			switch n.name.Local {
			case "altChunk", "subDoc", "object", "control":
				return false
			case "fldSimple":
				if !printableFieldInstruction(attribute(n, n.name.Space, "instr")) {
					return false
				}
			case "fldChar":
				switch attribute(n, n.name.Space, "fldCharType") {
				case "begin":
					if len(fields) >= 16 {
						return false
					}
					fields = append(fields, printField{})
				case "separate", "end":
					if len(fields) == 0 {
						return false
					}
					field := &fields[len(fields)-1]
					separate := attribute(n, n.name.Space, "fldCharType") == "separate"
					if field.separated && separate || !printableFieldInstruction(field.instruction) {
						return false
					}
					if separate {
						field.separated = true
					} else {
						fields = fields[:len(fields)-1]
					}
				default:
					return false
				}
			case "instrText", "delInstrText":
				if len(fields) == 0 || len(n.children) != 0 {
					return false
				}
				field := &fields[len(fields)-1]
				if field.separated || len(field.instruction)+n.text.Len() > 4096 {
					return false
				}
				field.instruction += n.text.String()
			}
		}
		for _, child := range n.children {
			if !walk(child) {
				return false
			}
		}
		return true
	}
	return walk(root) && len(fields) == 0
}

func printableFieldInstruction(instruction string) bool {
	if len(instruction) > 4096 || strings.ContainsAny(instruction, "{}\x00") {
		return false
	}
	command, _, _ := strings.Cut(strings.TrimSpace(instruction), " ")
	// Word and Writer can separate the command and its switches with tabs or
	// emit a switch directly after the command.
	if end := strings.IndexAny(command, "\t\n\r\\"); end >= 0 {
		command = command[:end]
	}
	switch strings.ToUpper(command) {
	case "DATE", "TIME", "PAGE", "NUMPAGES", "SECTION", "SECTIONPAGES", "REF", "PAGEREF", "NOTEREF", "TOC", "SEQ", "STYLEREF":
		return true
	default:
		return false
	}
}

// ExportPrintPDF creates a separate PDF at a new local path.
func ExportPrintPDF(ctx context.Context, source, destination string) error {
	if !strings.EqualFold(filepath.Ext(source), ".docx") || !strings.EqualFold(filepath.Ext(destination), ".pdf") {
		return errors.New("choose a DOCX source and a new PDF destination")
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("choose a PDF destination that does not exist")
	}
	content, err := readFile(source)
	if err != nil {
		return err
	}
	pdf, err := RenderPrintPDF(ctx, content)
	if err != nil {
		return err
	}
	return localoffice.PublishPDF(ctx, destination, pdf)
}
