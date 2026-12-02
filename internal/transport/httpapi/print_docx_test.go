package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/docx"
)

func TestDOCXPrintUsesCommittedLocalRevision(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "Print source.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Layout proof"}}); err != nil {
		t.Fatal(err)
	}
	server := NewWithTokens(nil, securityBrowserToken, securityMCPToken)
	defer server.Close()
	doc, err := server.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	request := func(id string, revision uint64, local bool) *httptest.ResponseRecorder {
		input := fmt.Sprintf(`{"sessionId":%q,"baseRevision":%d}`, id, revision)
		req := httptest.NewRequest("POST", "/api/docx/print-pdf?document="+doc.ID, strings.NewReader(input))
		req.AddCookie(&http.Cookie{Name: "xlsx_session", Value: securityBrowserToken})
		req.Header.Set("Origin", "http://example.com")
		if local {
			req.RemoteAddr = "127.0.0.1:8123"
		}
		res := httptest.NewRecorder()
		server.Handler().ServeHTTP(res, req)
		return res
	}
	for _, test := range []struct {
		id       string
		revision uint64
		local    bool
		status   int
	}{
		{doc.ID, doc.Revision + 1, true, http.StatusConflict},
		{"other", doc.Revision, true, http.StatusBadRequest},
		{doc.ID, doc.Revision, false, http.StatusForbidden},
	} {
		if result := request(test.id, test.revision, test.local); result.Code != test.status {
			t.Errorf("expected status %d, got %d: %s", test.status, result.Code, result.Body)
		}
	}
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		return
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	result := request(doc.ID, doc.Revision, true)
	if result.Code != http.StatusOK || result.Header().Get("Content-Type") != "application/pdf" ||
		result.Header().Get("X-Document-ID") != doc.ID ||
		result.Header().Get("X-Document-Revision") != fmt.Sprint(doc.Revision) ||
		!bytes.HasPrefix(result.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("expected exact local PDF export, got status %d", result.Code)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("PDF export changed the source: %v", err)
	}
}
