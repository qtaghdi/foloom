package httpapi

import (
	"bytes"
	"context"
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
	call := func(operations ...xlsx.Operation) *mcp.CallToolResult {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_operations", Arguments: map[string]any{
			"documentId": workbook.ID, "baseRevision": 2, "operations": operations,
		}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	invalid := xlsx.Operation{Type: "set_cell", Sheet: "Sheet1", Cell: "B2", Value: "Unknown"}
	if result := call(invalid); !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "data validation rejected") {
		t.Fatalf("MCP accepted invalid value: %+v", result)
	}
	const rejected = `{"baseRevision":2,"operations":[{"type":"set_cell","sheet":"Sheet1","cell":"B3","value":"Unknown"}]}`
	if result := workspaceRequest(api, http.MethodPost, writePath, rejected); result.Code != http.StatusBadRequest || !bytes.Contains(result.Body.Bytes(), []byte("data validation rejected")) {
		t.Fatalf("browser accepted invalid value: %d %s", result.Code, result.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, before) {
		t.Fatalf("rejected requests changed the OOXML: %v", err)
	}
	invalid.Value = "Closed"
	if result := call(invalid); result.IsError {
		t.Fatal(result.Content)
	}
	read := workspaceRequest(api, http.MethodGet, "/api/range?document="+workbook.ID+"&sheet=Sheet1&range=B2:B3", "")
	if read.Code != http.StatusOK || !bytes.Contains(read.Body.Bytes(), []byte(`"value":"Closed"`)) || !bytes.Contains(read.Body.Bytes(), []byte("Open,Closed")) {
		t.Fatalf("browser did not see MCP value and persisted rule: %d %s", read.Code, read.Body)
	}
}
