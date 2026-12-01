package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConvertPPTCommandReportsUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert-ppt"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), pptConversionUsage) {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
}

func TestConvertPPTWithLibreOffice(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Impress import and export")
	}
	executable, err := exec.LookPath("soffice")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	fixture, err := os.ReadFile("../../testdata/ppt/import-source.fodp")
	if err != nil {
		t.Fatal(err)
	}
	flatPath := filepath.Join(root, "Source Deck.fodp")
	if err := os.WriteFile(flatPath, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(root, "impress-profile"))}
	convertWithImpress := func(input, inputFilter, outputDir, outputFilter string) {
		t.Helper()
		cmd := exec.Command(executable, "-env:UserInstallation="+profile.String(),
			"--headless", "--infilter="+inputFilter, "--convert-to", outputFilter, "--outdir", outputDir, input)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Impress conversion: %v, %s", err, output)
		}
	}
	convertWithImpress(flatPath, "OpenDocument Presentation Flat XML", root, "ppt:MS PowerPoint 97")
	source := filepath.Join(root, "Source Deck.ppt")
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "Converted Deck.pptx")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"convert-ppt", source, target}, &stdout, &stderr); code != 0 {
		t.Fatalf("Foloom conversion: exit %d, %s", code, &stderr)
	}
	assertImpressRoundTripText(t, target)

	reopened := filepath.Join(root, "Impress Save")
	if err := os.Mkdir(reopened, 0o700); err != nil {
		t.Fatal(err)
	}
	const pptxFilter = "Impress MS PowerPoint 2007 XML"
	convertWithImpress(target, pptxFilter, reopened, "pptx:"+pptxFilter)
	assertImpressRoundTripText(t, filepath.Join(reopened, filepath.Base(target)))

	if code := run([]string{"convert-ppt", source, target}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "이미 파일이 있습니다") {
		t.Fatalf("conversion should refuse overwrite: exit %d, %s", code, &stderr)
	}
	after, err := os.ReadFile(source)
	if err != nil || sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatalf("original PPT changed: %v", err)
	}
}

func assertImpressRoundTripText(t *testing.T, presentation string) {
	t.Helper()
	archive, err := zip.OpenReader(presentation)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	slide, err := archive.Open("ppt/slides/slide1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer slide.Close()
	decoder := xml.NewDecoder(slide)
	var text strings.Builder
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		element, ok := token.(xml.StartElement)
		if ok && element.Name.Local == "t" && element.Name.Space == "http://schemas.openxmlformats.org/drawingml/2006/main" {
			var run string
			if err := decoder.DecodeElement(&run, &element); err != nil {
				t.Fatal(err)
			}
			text.WriteString(run)
		}
	}
	if !strings.Contains(text.String(), "Foloom 기존 슬라이드") {
		t.Fatalf("slide text changed: %q", text.String())
	}
}
