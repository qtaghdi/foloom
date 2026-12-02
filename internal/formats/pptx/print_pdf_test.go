package pptx

import (
	"bytes"
	"context"
	"os"
	"testing"
)

func TestRenderPrintPDFWithImpress(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to use Impress")
	}
	deck := bytes.Clone(starter)
	pdf, err := RenderPrintPDF(context.Background(), deck)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Equal(deck, starter) {
		t.Fatal("expected a PDF produced from an unchanged presentation")
	}
}
