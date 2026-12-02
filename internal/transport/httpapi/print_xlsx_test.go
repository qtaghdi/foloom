package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestXLSXPrintPlanUsesExplicitLocalRevision(t *testing.T) {
	server, path := newSecurityServer(t)
	defer server.Close()
	doc := openWorkspaceFile(t, server, path)
	request := func(id string, revision int, local bool) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"sessionId":%q,"baseRevision":%d}`, id, revision)
		req := httptest.NewRequest(http.MethodPost, "/api/xlsx/print-plan?document="+doc.ID, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "xlsx_session", Value: securityBrowserToken})
		req.Header.Set("Origin", "http://example.com")
		if local {
			req.RemoteAddr = "127.0.0.1:8123"
		}
		recorder := httptest.NewRecorder()
		server.Handler().ServeHTTP(recorder, req)
		return recorder
	}
	if response := request(doc.ID, 1, true); response.Code != 200 || response.Header().Get("X-Document-ID") != doc.ID ||
		response.Header().Get("X-Document-Revision") != "1" || !strings.Contains(response.Body.String(), "Sheet1") {
		t.Fatalf("local print plan: %d %s", response.Code, response.Body)
	}
	for _, test := range []struct {
		id       string
		revision int
		local    bool
		status   int
	}{
		{doc.ID, 2, true, 409},
		{"wrong", 1, true, 400},
		{doc.ID, 1, false, 403},
	} {
		if response := request(test.id, test.revision, test.local); response.Code != test.status {
			t.Errorf("expected %d, got %d %s", test.status, response.Code, response.Body)
		}
	}
}
