package ppt

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConvertPublishesValidOutputWithoutChangingSource(t *testing.T) {
	root := t.TempDir()
	source, target := arrangeConversion(t, root)
	err := convert(context.Background(), source, target, func(_ context.Context, stage string) error {
		if err := os.WriteFile(filepath.Join(stage, "presentation.ppt"), []byte("engine writes to copy"), 0o600); err != nil {
			t.Fatal(err)
		}
		writeTestArchive(t, filepath.Join(stage, "presentation.pptx"), "/ppt/slides/slide1.xml")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertSourceUnchanged(t, source)
	if err := validateOutput(target); err != nil {
		t.Fatal(err)
	}
	assertStageRemoved(t, root)
}

func TestConvertCleansUpAfterFailureOrConcurrentDestination(t *testing.T) {
	for _, test := range []struct {
		name       string
		concurrent bool
		run        func(*testing.T, string, string) error
	}{
		{"engine failure", false, func(_ *testing.T, _, _ string) error {
			return errors.New("engine failed")
		}},
		{"missing output", false, func(_ *testing.T, _, _ string) error {
			return nil
		}},
		{"damaged output", false, func(t *testing.T, stage, _ string) error {
			if err := os.WriteFile(filepath.Join(stage, "presentation.pptx"), []byte("incomplete"), 0o600); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{"referenced slide missing", false, func(t *testing.T, stage, _ string) error {
			writeTestArchive(t, filepath.Join(stage, "presentation.pptx"), "../slides/slide9.xml")
			return nil
		}},
		{"destination created concurrently", true, func(t *testing.T, stage, target string) error {
			writeTestArchive(t, filepath.Join(stage, "presentation.pptx"), "slides/slide1.xml")
			if err := os.WriteFile(target, []byte("existing"), 0o600); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source, target := arrangeConversion(t, root)
			err := convert(context.Background(), source, target, func(_ context.Context, stage string) error {
				return test.run(t, stage, target)
			})
			if err == nil {
				t.Fatal("conversion succeeded")
			}
			if contents, err := os.ReadFile(target); test.concurrent {
				if err != nil || string(contents) != "existing" {
					t.Fatalf("destination changed: %q, %v", contents, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed conversion left a destination: %v", err)
			}
			assertSourceUnchanged(t, source)
			assertStageRemoved(t, root)
		})
	}
}

func TestConvertRejectsBadSourceAndExistingPathBeforeEngine(t *testing.T) {
	for _, name := range []string{"wrong extension", "invalid signature", "existing output", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			source, target := arrangeConversion(t, root)
			ctx := context.Background()
			switch name {
			case "wrong extension":
				source += ".pptx"
			case "invalid signature":
				if err := os.WriteFile(source, make([]byte, 512), 0o600); err != nil {
					t.Fatal(err)
				}
			case "existing output":
				if err := os.WriteFile(target, []byte("existing"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			err := convert(ctx, source, target, func(_ context.Context, _ string) error {
				t.Fatal("converter should not run")
				return nil
			})
			if err == nil {
				t.Fatal("conversion succeeded")
			}
			assertStageRemoved(t, root)
		})
	}
}

func arrangeConversion(t *testing.T, root string) (source, target string) {
	t.Helper()
	source = filepath.Join(root, "Source Deck.PPT")
	if err := os.WriteFile(source, sourceContents(), 0o600); err != nil {
		t.Fatal(err)
	}
	return source, filepath.Join(root, "New Deck.PPTX")
}

func sourceContents() []byte {
	data := make([]byte, 512)
	copy(data, compoundFileSignature)
	return data
}

func assertSourceUnchanged(t *testing.T, source string) {
	t.Helper()
	got, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(got, sourceContents()) {
		t.Fatalf("source changed: %v", err)
	}
}

func assertStageRemoved(t *testing.T, root string) {
	t.Helper()
	leftovers, err := filepath.Glob(filepath.Join(root, ".foloom-ppt-*"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("conversion staging folders remain: %v, %v", leftovers, err)
	}
}

func writeTestArchive(t *testing.T, filename, slideTarget string) {
	t.Helper()
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, contents := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
			<Override PartName="/ppt/presentation.xml" ContentType="` + presentationContentType + `"/>
			<Override PartName="/ppt/slides/slide1.xml" ContentType="` + slideContentType + `"/>
			</Types>`,
		"_rels/.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
			<Relationship Id="rId1" Type="` + relationshipsNamespace + `officeDocument" Target="ppt/presentation.xml"/>
			</Relationships>`,
		"ppt/presentation.xml": `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
			xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
			<p:sldIdLst><p:sldId r:id="rId2"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
			<Relationship Id="rId2" Type="` + relationshipsNamespace + `slide" Target="` + slideTarget + `"/>
			</Relationships>`,
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`,
	} {
		member, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := strings.NewReader(contents).WriteTo(member); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}
