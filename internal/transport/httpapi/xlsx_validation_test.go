package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

func TestXLSXValidationBrowserAndMCPUseSavedRule(t *testing.T) {
	api, path := newSecurityServer(t)
	defer api.Close()
	workbook := openWorkspaceFile(t, api, path)
	writePath := "/api/operations?document=" + workbook.ID
	author := `{"baseRevision":1,"operations":[{"type":"set_data_validation","sheet":"Sheet1","range":"B2:B3","validation":{"type":"list","options":["Open","Closed"]}}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, author); result.Code != http.StatusOK {
		t.Fatalf("browser author: %d %s", result.Code, result.Body)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := api.mcpServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "rules-qa", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	call := func(name string, operations ...xlsx.Operation) *mcp.CallToolResult {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{
			"documentId": workbook.ID, "baseRevision": 2, "operations": operations,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	invalid := xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Unknown"}
	if result := call("apply_operations", invalid); !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "data validation rejected") {
		t.Fatalf("MCP accepted invalid value: %+v", result)
	}
	if result := call("apply_user_operations", invalid); !result.IsError || result.Meta["com.foloom/errorCode"] != dataValidationRejected {
		t.Fatalf("MCP App did not receive a validation rejection code: %+v", result)
	}
	const rejected = `{"baseRevision":2,"operations":[{"type":"set_cell","sheet":"Sheet1","cell":"B3","value":"Unknown"}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, rejected); result.Code != http.StatusBadRequest ||
		!bytes.Contains(result.Body.Bytes(), []byte("data validation rejected")) || !bytes.Contains(result.Body.Bytes(), []byte(`"code":"data_validation_rejected"`)) {
		t.Fatalf("browser accepted invalid value: %d %s", result.Code, result.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("rejected requests changed the OOXML: %v", err)
	}
	invalid.Value = "Closed"
	if result := call("apply_operations", invalid); result.IsError {
		t.Fatal(result.Content)
	}
	read := workspaceRequest(api, http.MethodGet, "/api/range?document="+workbook.ID+"&sheet=Sheet1&range=B2:B3", "")
	if read.Code != http.StatusOK || !bytes.Contains(read.Body.Bytes(), []byte(`"value":"Closed"`)) || !bytes.Contains(read.Body.Bytes(), []byte("Open,Closed")) {
		t.Fatalf("browser did not see MCP value and persisted rule: %d %s", read.Code, read.Body)
	}
}

func TestXLSXConditionalRuleBrowserAndMCP(t *testing.T) {
	api, path := newSecurityServer(t)
	defer api.Close()
	workbook := openWorkspaceFile(t, api, path)
	writePath := "/api/operations?document=" + workbook.ID
	create := `{"baseRevision":1,"operations":[{"type":"set_conditional_format","sheet":"Sheet1","range":"A2:A6","conditional":{"operator":"greaterThan","minimum":12,"fill":"#FFE5AD"}}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, create); result.Code != http.StatusOK {
		t.Fatalf("browser author: %d %s", result.Code, result.Body)
	}

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := api.mcpServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "rules-qa", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	const rangePath = "/api/range?sheet=Sheet1&range=A2:A6&document="
	read := workspaceRequest(api, http.MethodGet, rangePath+workbook.ID, "")
	if read.Code != http.StatusOK || !bytes.Contains(read.Body.Bytes(), []byte(`"existingPriority":1`)) || !bytes.Contains(read.Body.Bytes(), []byte(`"fill":"#FFE5AD"`)) {
		t.Fatalf("browser read: %d %s", read.Code, read.Body)
	}
	priority := 1
	removed, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_operations", Arguments: map[string]any{
		"documentId": workbook.ID, "baseRevision": 2,
		"operations": []xlsx.Operation{{Type: "delete_conditional_format", Sheet: "Sheet1", Range: "A2:A6", RulePriority: &priority}},
	}})
	if err != nil || removed.IsError {
		t.Fatalf("MCP removal: %+v %v", removed, err)
	}
	read = workspaceRequest(api, http.MethodGet, rangePath+workbook.ID, "")
	if read.Code != http.StatusOK || bytes.Contains(read.Body.Bytes(), []byte(`"conditionalRules"`)) {
		t.Fatalf("browser read after MCP removal: %d %s", read.Code, read.Body)
	}
}

func TestXLSXNativeTableBrowserAndMCP(t *testing.T) {
	api, path := newSecurityServer(t)
	defer api.Close()
	workbook := openWorkspaceFile(t, api, path)
	writePath := "/api/operations?document=" + workbook.ID
	headers := `{"baseRevision":1,"operations":[{"type":"paste_range","sheet":"Sheet1","range":"A1:B2","cells":[[{"value":"Product"},{"value":"Score"}],[{"value":"Alpha"},{"value":3}]]}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, headers); result.Code != http.StatusOK {
		t.Fatalf("save browser headers: %d %s", result.Code, result.Body)
	}

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := api.mcpServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "table-qa", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	noFilter := false
	created, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_operations", Arguments: map[string]any{
		"documentId": workbook.ID, "baseRevision": 2,
		"operations": []xlsx.Operation{{Type: "create_table", Sheet: "Sheet1", Range: "A1:B2", TableName: "InventoryTable", TableAutoFilter: &noFilter}},
	}})
	if err != nil || created.IsError {
		t.Fatalf("MCP table creation: %+v %v", created, err)
	}
	read := workspaceRequest(api, http.MethodGet, "/api/range?sheet=Sheet1&range=A1:B2&document="+workbook.ID, "")
	if read.Code != http.StatusOK || !bytes.Contains(read.Body.Bytes(), []byte(`"tables":[{"name":"InventoryTable","range":"A1:B2"`)) {
		t.Fatalf("browser table read: %d %s", read.Code, read.Body)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	table, err := archive.Open("xl/tables/table1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer table.Close()
	content, err := io.ReadAll(table)
	if err != nil || bytes.Contains(content, []byte("<autoFilter ")) {
		t.Fatalf("unchecked filter appeared in OOXML: %s %v", content, err)
	}
}

func TestXLSXNativeTableFilterBrowserAndMCP(t *testing.T) {
	api, path := newSecurityServer(t)
	defer api.Close()
	workbook := openWorkspaceFile(t, api, path)
	writePath := "/api/operations?document=" + workbook.ID
	for _, body := range []string{
		`{"baseRevision":1,"operations":[{"type":"paste_range","sheet":"Sheet1","range":"A1:A3","cells":[[{"value":"Product"}],[{"value":"Alpha"}],[{"value":"Beta"}]]}]}`,
		`{"baseRevision":2,"operations":[{"type":"create_table","sheet":"Sheet1","range":"A1:A3","tableName":"InventoryTable"}]}`,
	} {
		if result := workspaceRequest(api, http.MethodPost, writePath, body); result.Code != http.StatusOK {
			t.Fatalf("prepare table: %d %s", result.Code, result.Body)
		}
	}
	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server, err := api.mcpServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "filter-qa", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	filtered, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_operations", Arguments: map[string]any{
		"documentId": workbook.ID, "baseRevision": 3,
		"operations": []xlsx.Operation{{Type: "set_table_filter", Sheet: "Sheet1", TableName: "InventoryTable",
			TableFilter: &xlsx.TableFilter{Column: 1, Values: []string{"Alpha"}}}},
	}})
	if err != nil || filtered.IsError {
		t.Fatalf("MCP table filter: %+v %v", filtered, err)
	}
	readPath := "/api/range?sheet=Sheet1&range=A1:A3&document=" + workbook.ID
	read := workspaceRequest(api, http.MethodGet, readPath, "")
	if read.Code != http.StatusOK || !bytes.Contains(read.Body.Bytes(), []byte(`"hiddenRows":[3]`)) {
		t.Fatalf("browser read: %d %s", read.Code, read.Body)
	}
	clear := `{"baseRevision":4,"operations":[{"type":"clear_table_filter","sheet":"Sheet1","tableName":"InventoryTable"}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, clear); result.Code != http.StatusOK {
		t.Fatalf("clear browser filter: %d %s", result.Code, result.Body)
	}
	read = workspaceRequest(api, http.MethodGet, readPath, "")
	if read.Code != http.StatusOK || bytes.Contains(read.Body.Bytes(), []byte(`"hiddenRows"`)) {
		t.Fatalf("browser read after clear: %d %s", read.Code, read.Body)
	}
}
