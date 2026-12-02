package pptx

import (
	"context"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

// RenderPrintPDF produces static pages for the supplied committed presentation.
func RenderPrintPDF(ctx context.Context, content []byte) ([]byte, error) {
	archive, slides, _, err := readPackage(content)
	if err != nil {
		return nil, err
	}
	if len(slides) == 0 {
		return nil, localoffice.ErrUnsafe
	}
	if err := localoffice.ValidateStaticPackage(archive); err != nil {
		return nil, err
	}
	return localoffice.RenderPDF(ctx, content, ".pptx", "impress_pdf_Export")
}
