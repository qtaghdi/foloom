package localoffice

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const MaxPDFBytes = 32 << 20

var (
	ErrUnavailable = errors.New("LibreOffice is required for PDF export")
	ErrBusy        = errors.New("another PDF export is in progress")
	ErrUnsafe      = errors.New("this document contains content that needs manual review before PDF export")
	pdfSlot        = make(chan struct{}, 1)
)

// ValidateStaticPackage rejects linked data, scripts and activated objects in
// the same bounded package that will be given to the local converter.
func ValidateStaticPackage(archive *zip.Reader) error {
	for _, part := range archive.File {
		name := strings.ToLower(part.Name)
		for _, segment := range strings.Split(name, "/") {
			switch segment {
			case "activex", "webextensions", "macrosheets", "externallinks", "embeddings", "ctrlprops":
				return ErrUnsafe
			}
		}
		if strings.Contains(name, "vbaproject") || strings.Contains(name, "customui/") {
			return ErrUnsafe
		}
		if strings.HasSuffix(name, ".rels") {
			if err := validateRelationships(part); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRelationships(part *zip.File) error {
	content, err := part.Open()
	if err != nil {
		return ErrUnsafe
	}
	defer content.Close()
	const maxRelationships = 4 << 20
	if part.UncompressedSize64 > maxRelationships {
		return ErrUnsafe
	}
	decoder := xml.NewDecoder(io.LimitReader(content, maxRelationships+1))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrUnsafe
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		for _, attribute := range start.Attr {
			value := strings.ToLower(attribute.Value)
			switch attribute.Name.Local {
			case "TargetMode":
				if value != "" && value != "internal" {
					return ErrUnsafe
				}
			case "Target":
				path, err := url.PathUnescape(value)
				if err != nil || strings.Contains(path, ":") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
					return ErrUnsafe
				}
			case "Type":
				if strings.HasSuffix(value, "/oleobject") || strings.HasSuffix(value, "/control") ||
					strings.HasSuffix(value, "/vbaproject") || strings.HasSuffix(value, "/externallink") ||
					strings.HasSuffix(value, "/webextension") {
					return ErrUnsafe
				}
			}
		}
	}
}

func RenderPDF(ctx context.Context, content []byte, extension, filter string) ([]byte, error) {
	select {
	case pdfSlot <- struct{}{}:
		defer func() { <-pdfSlot }()
	default:
		return nil, ErrBusy
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	executable, err := Executable()
	if err != nil {
		return nil, ErrUnavailable
	}
	stage, err := os.MkdirTemp("", "foloom-office-print-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err := PrepareProfile(stage); err != nil {
		return nil, err
	}
	source := filepath.Join(stage, "document"+extension)
	if err := os.WriteFile(source, content, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, ProfileArgument(stage),
		"--headless", "--convert-to", "pdf:"+filter, "--outdir", stage, source)
	command.Dir = stage
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("LibreOffice PDF export failed: %w", err)
	}
	result, err := os.Open(filepath.Join(stage, "document.pdf"))
	if err != nil {
		return nil, errors.New("LibreOffice did not produce a PDF")
	}
	defer result.Close()
	pdf, err := io.ReadAll(io.LimitReader(result, MaxPDFBytes+1))
	if err != nil {
		return nil, err
	}
	if len(pdf) > MaxPDFBytes || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		return nil, errors.New("LibreOffice returned an invalid or oversized PDF")
	}
	return pdf, nil
}

// PublishPDF puts complete bytes at a new path on the same volume.
func PublishPDF(ctx context.Context, destination string, pdf []byte) error {
	file, err := os.CreateTemp(filepath.Dir(destination), ".foloom-office-pdf-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(pdf)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Link(file.Name(), destination)
}
