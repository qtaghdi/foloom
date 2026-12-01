package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

func TestNewXLSXWorkspaceEditsAndDownloadsIsolatedCopy(t *testing.T) {
	api, originalPath := newSecurityServer(t)
	defer api.Close()
	original := openWorkspaceFile(t, api, originalPath)
	request := documentWorkspaceRequest(t, api)
	const route = "/api/documents/new-xlsx"
	input := map[string]string{"name": "한글 예산"}
	if response := request(http.MethodPost, route, "", input, false); response.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated create accepted", response.Code)
	}
	response := workspaceRequest(api, http.MethodPost, route, `{"name":"wrong.docx"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatal("wrong extension accepted", response.Code)
	}
	response = workspaceRequest(api, http.MethodPost, route, `{"name":"한글 예산"}`)
	if response.Code != http.StatusCreated {
		t.Fatal(response.Code, response.Body.String())
	}
	var opened openedDocument
	if err := json.Unmarshal(response.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.ID == original.ID || opened.Name != "한글 예산.xlsx" || opened.Path != "" || !opened.Uploaded || opened.Origin != "new" || opened.Kind != "xlsx" {
		t.Fatalf("unexpected working copy %+v", opened)
	}
	workingDir := api.documents[opened.ID].cleanupDir
	if response := workspaceRequest(api, http.MethodPost, route, `{"name":"한글 예산.XLSX"}`); response.Code != http.StatusConflict {
		t.Fatal("duplicate name accepted", response.Code)
	}
	scope := "?document=" + opened.ID
	const write = `{"baseRevision":1,"operations":[{"type":"set_cell","sheet":"Sheet1","cell":"A1","value":"새 통합 문서"}]}`
	if response := workspaceRequest(api, http.MethodPost, "/api/operations"+scope, write); response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := workspaceRequest(api, http.MethodGet, "/api/range?document="+original.ID+"&sheet=Sheet1&range=A1", ""); !bytes.Contains(response.Body.Bytes(), []byte(securityCellContent)) {
		t.Fatal("existing workbook changed")
	}
	response = workspaceRequest(api, http.MethodGet, "/api/download"+scope+"&session="+opened.ID+"&revision=2", "")
	if response.Code != http.StatusOK {
		t.Fatal(response.Code, response.Body.String())
	}
	download := filepath.Join(t.TempDir(), opened.Name)
	if err := os.WriteFile(download, response.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	workbook, err := xlsx.Open(download)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	cells, err := workbook.ReadRange("Sheet1", "A1")
	if err != nil || cells.Rows[0][0].Value != "새 통합 문서" {
		t.Fatalf("download reopened with unexpected contents %+v, %v", cells, err)
	}
	if response := workspaceRequest(api, http.MethodDelete, "/api/documents/"+opened.ID, ""); response.Code != http.StatusNoContent {
		t.Fatal(response.Code, response.Body.String())
	}
	if _, err := os.Stat(workingDir); !os.IsNotExist(err) {
		t.Fatal("closed workbook working copy retained")
	}
}

func TestCreateWorkbookMCPReturnsEditableRevision(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	api.browserBaseURL = "http://127.0.0.1:54321"
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := api.mcpServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	call := func(name string, arguments any) *mcp.CallToolResult {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	path := filepath.Join(t.TempDir(), "new.xlsx")
	created := call("create_workbook", createWorkbookInput{Path: path})
	if created.IsError {
		t.Fatal(created.Content)
	}
	payload, err := json.Marshal(created.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var opened openWorkbookResponse
	if err := json.Unmarshal(payload, &opened); err != nil {
		t.Fatal(err)
	}
	launchURL, err := url.Parse(opened.BrowserURL)
	if err != nil || launchURL.Host != "127.0.0.1:54321" || launchURL.Query().Get("document") != opened.ID ||
		opened.ID == "" || opened.Name != "new.xlsx" || opened.Revision != 1 || !reflect.DeepEqual(opened.Sheets, []string{"Sheet1"}) {
		t.Fatalf("unexpected MCP workbook %+v", opened)
	}
	write := map[string]any{
		"documentId":   opened.ID,
		"baseRevision": opened.Revision,
		"operations":   []xlsx.Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "MCP first edit"}},
	}
	if result := call("apply_operations", write); result.IsError {
		t.Fatal(result.Content)
	}
	if result := call("confirm_workbook_save", savedFileInput{SessionID: opened.ID, BaseRevision: 2}); result.IsError {
		t.Fatal(result.Content)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if result := call("create_workbook", createWorkbookInput{Path: path}); !result.IsError {
		t.Fatal("duplicate MCP create unexpectedly succeeded")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing workbook was altered", err)
	}
	reopened, err := xlsx.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := reopened.ReadRange("Sheet1", "B2")
	revision := reopened.Snapshot().Revision
	_ = reopened.Close()
	if err != nil || cells.Rows[0][0].Value != "MCP first edit" || revision != 2 {
		t.Fatalf("unexpected saved workbook %+v %v", cells, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if result := call("create_workbook", createWorkbookInput{Path: path}); !result.IsError {
		t.Fatal("create accepted the path of a still-open workbook")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("create changed a path retained by an open document", err)
	}
}
