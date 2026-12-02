// Package officeqa verifies interoperability across the format session boundaries.
package officeqa

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

func requireLibreOffice(t *testing.T) string {
	t.Helper()
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 for native LibreOffice Open XML save")
	}
	executable, err := localoffice.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return executable
}

func resaveWithLibreOffice(t *testing.T, executable, source, filter string) string {
	t.Helper()
	stage := t.TempDir()
	if err := localoffice.PrepareProfile(stage); err != nil {
		t.Fatal(err)
	}
	before := documentBytes(t, source)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	version, err := exec.CommandContext(ctx, executable, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("LibreOffice version: %s: %v", version, err)
	}
	t.Log(strings.TrimSpace(string(version)))
	output, err := exec.CommandContext(ctx, executable, localoffice.ProfileArgument(stage),
		"--headless", "--convert-to", filter, "--outdir", stage, source).CombinedOutput()
	if err != nil {
		t.Fatalf("LibreOffice conversion: %s: %v", output, err)
	}
	t.Log(strings.TrimSpace(string(output)))
	result := filepath.Join(stage, filepath.Base(source))
	if got, err := os.Stat(result); err != nil || got.Size() == 0 {
		t.Fatalf("LibreOffice did not resave the document: %s: %v", output, err)
	}
	if !bytes.Equal(before, documentBytes(t, source)) {
		t.Fatal("resaving the copy changed the source")
	}
	return result
}

func documentBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
