package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/pptx"
)

func TestPresentationWorkspaceAndMCP(t *testing.T) {
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	request := documentWorkspaceRequest(t, api)
	name := map[string]string{"name": "회의"}
	if w := request("POST", "/api/documents/new-pptx", "", name, false); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("POST", "/api/documents/new-pptx", "https://external.example", name, true); w.Code != http.StatusForbidden {
		t.Fatal(w.Code, w.Body.String())
	}
	w := request("POST", "/api/documents/new-pptx", "", name, true)
	if w.Code != http.StatusCreated {
		t.Fatal(w.Code, w.Body.String())
	}
	var opened openedDocument
	if err := json.Unmarshal(w.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Kind != "pptx" || opened.Name != "회의.pptx" || !opened.Uploaded || opened.Path != "" {
		t.Fatalf("unexpected descriptor: %+v", opened)
	}
	if w := request("POST", "/api/documents/new-pptx", "", name, true); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	scoped := "?document=" + opened.ID
	client := docxClient(t, api)
	call := func(tool string, args any) *mcp.CallToolResult {
		t.Helper()
		result, err := client.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if result := call("get_pptx", presentationTarget{DocumentID: opened.ID}); result.IsError {
		t.Fatalf("MCP read: %+v", result)
	}
	structure := presentationWrite{DocumentID: opened.ID, BaseRevision: 1, Operations: []pptx.Operation{{Structure: &pptx.SlideStructureEdit{Append: true, Layout: 1}}}}
	if result := call("apply_pptx_operations", structure); result.IsError {
		t.Fatalf("MCP append: %+v", result)
	}
	structure.BaseRevision = 2
	structure.Operations[0].Structure = &pptx.SlideStructureEdit{Delete: 2}
	if w := request("POST", "/api/pptx/operations"+scoped, "", structure, true); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	structure.BaseRevision = 3
	structure.Operations[0].Structure = &pptx.SlideStructureEdit{Delete: 1}
	if w := request("POST", "/api/pptx/operations"+scoped, "", structure, true); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	edit := presentationWrite{DocumentID: opened.ID, BaseRevision: 3, Operations: []pptx.Operation{{Slide: 1, Run: 1, ExpectedText: "제목", Text: "회의 안건"}}}
	if w := request("POST", "/api/pptx/operations"+scoped, "", edit, true); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if result := call("apply_pptx_operations", edit); !result.IsError {
		t.Fatal("stale MCP write succeeded")
	}
	edit.BaseRevision = 4
	edit.Operations = []pptx.Operation{{Slide: 1, Run: 2, ExpectedText: "내용", Text: "공유 저장"}}
	if result := call("apply_pptx_operations", edit); result.IsError {
		t.Fatalf("MCP write: %+v", result)
	}
	w = request("GET", "/api/download"+scoped+"&session="+opened.ID+"&revision=5", "", nil, true)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.presentationml.presentation" {
		t.Fatal(w.Code, w.Body.String())
	}
	private := api.documents[opened.ID].server.presentation.Path()
	disk, err := os.ReadFile(private)
	if err != nil || !bytes.Equal(disk, w.Body.Bytes()) {
		t.Fatal("download differs from disk", err)
	}
	history := presentationHistoryRequest{DocumentID: opened.ID, BaseRevision: 5, Direction: "undo"}
	historyURL := "/api/pptx/history" + scoped
	if w := request("POST", historyURL, "", history, false); w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("POST", historyURL, "https://external.example", history, true); w.Code != http.StatusForbidden {
		t.Fatal(w.Code, w.Body.String())
	}
	mismatch := history
	mismatch.DocumentID = "other"
	if w := request("POST", historyURL, "", mismatch, true); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request("POST", historyURL, "", history, true)
	var restored pptx.Snapshot
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &restored) != nil ||
		restored.Revision != 6 || !restored.CanRedo || restored.Slides[0].Runs[1] != "내용" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("POST", historyURL, "", history, true); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	history.Direction = "redo"
	if !call("restore_pptx_history", history).IsError {
		t.Fatal("stale MCP restore succeeded")
	}
	history.BaseRevision = restored.Revision
	if result := call("restore_pptx_history", history); result.IsError {
		t.Fatalf("MCP redo: %+v", result)
	}
	w = request("GET", "/api/download"+scoped+"&session="+opened.ID+"&revision=7", "", nil, true)
	if w.Code != http.StatusOK || !bytes.Equal(disk, w.Body.Bytes()) {
		t.Fatal("redo download differs from original saved bytes", w.Code)
	}

	authoring := presentationWrite{DocumentID: opened.ID, BaseRevision: 7, Operations: []pptx.Operation{{Slide: 1,
		Authoring: &pptx.SlideObjectEdit{Add: &pptx.ObjectAddition{Kind: "textBox", Text: "MCP 작성",
			Geometry: pptx.Geometry{X: 360000, Y: 360000, CX: 1800000, CY: 720000}}}}}}
	if result := call("apply_pptx_operations", authoring); result.IsError {
		t.Fatalf("MCP authoring: %+v", result)
	}
	w = request("GET", "/api/pptx"+scoped, "", nil, true)
	var authored pptx.Snapshot
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &authored) != nil || authored.Revision != 8 ||
		authored.Slides[0].Runs[len(authored.Slides[0].Runs)-1] != "MCP 작성" {
		t.Fatal(w.Code, w.Body.String())
	}

	authoring.BaseRevision = authored.Revision
	authoring.Operations[0].Authoring = &pptx.SlideObjectEdit{Add: &pptx.ObjectAddition{Kind: "picture",
		Base64:   "iVBORw0KGgoAAAANSUhEUgAAAFAAAAAoCAIAAADmAupWAAAAS0lEQVR4nO3PAQkAIBDAQGsY2g5GNYawP1iA3drnjmp9PwAGBgYGBgYeE3A94HrA9YDrAdcDrgdcD7gecD3gesD1gOsB1wOuB1zvAbpZ6+Lh26exAAAAAElFTkSuQmCC",
		Geometry: pptx.Geometry{X: 360000, Y: 360000, CX: 1800000, CY: 900000}}}
	if result := call("apply_pptx_operations", authoring); result.IsError {
		t.Fatalf("MCP picture authoring: %+v", result)
	}
	w = request("GET", "/api/pptx"+scoped, "", nil, true)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &authored) != nil || authored.Revision != 9 {
		t.Fatal(w.Code, w.Body.String())
	}
	last := authored.Slides[0].Objects[len(authored.Slides[0].Objects)-1]
	if last.Kind != "picture" || !last.AspectLocked || last.Authoring == nil || !last.Authoring.Delete {
		t.Fatalf("expected native picture: %+v", last)
	}

	pictureURL := "/api/pptx/picture" + scoped + "&slide=1&object=" + strconv.FormatUint(uint64(last.ID), 10)
	if w := request("GET", pictureURL+"&revision=9", "", nil, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized picture: %d", w.Code)
	}
	if w := request("GET", pictureURL+"&revision=8", "", nil, true); w.Code != http.StatusConflict {
		t.Fatalf("stale picture: %d", w.Code)
	}
	raw, err := base64.StdEncoding.DecodeString(authoring.Operations[0].Authoring.Add.Base64)
	if err != nil {
		t.Fatal(err)
	}
	w = request("GET", pictureURL+"&revision=9", "", nil, true)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!bytes.Equal(w.Body.Bytes(), raw) {
		t.Fatalf("unexpected scoped picture response: %d, %v", w.Code, w.Header())
	}
	if w := request("GET", pictureURL+"&revision=9", "", nil, true); last.Preview == nil || last.Preview.Kind != "picture" || w.Code != http.StatusOK {
		t.Fatalf("no picture preview: %+v", last)
	}
	if w := request("GET", "/api/pptx/picture"+scoped+"&slide=1&object=9999&revision=9", "", nil, true); w.Code != http.StatusNotFound {
		t.Fatalf("unknown picture: %d", w.Code)
	}

	w = request("DELETE", "/api/documents/"+opened.ID, "", nil, true)
	if w.Code != http.StatusNoContent {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatalf("private file retained: %v", err)
	}
	if w := request("GET", "/api/pptx"+scoped, "", nil, true); w.Code != http.StatusNotFound {
		t.Fatal(w.Code, w.Body.String())
	}

	path := filepath.Join(t.TempDir(), "agent.pptx")
	if result := call("create_pptx", presentationPath{Path: path}); result.IsError {
		t.Fatalf("MCP create: %+v", result)
	}
	if result := call("open_pptx", presentationPath{Path: path}); result.IsError {
		t.Fatalf("MCP open: %+v", result)
	}
	if result := call("create_pptx", presentationPath{Path: path}); !result.IsError {
		t.Fatal("MCP overwrote a presentation")
	}
}
