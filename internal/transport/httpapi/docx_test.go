package httpapi

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/docx"
)

func docxClient(t *testing.T, api *Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, e := api.mcpServer().Connect(ctx, st, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { ss.Close() })
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "docx-test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}
func TestDOCXMCPAndBrowserShareCommits(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	api.browserBaseURL = "http://127.0.0.1:9876"
	client := docxClient(t, api)
	call := func(name string, input any) *mcp.CallToolResult {
		t.Helper()
		r, e := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	if !call("get_docx", map[string]any{}).IsError {
		t.Fatal("unopened DOCX read succeeded")
	}
	path := filepath.Join(t.TempDir(), "new.docx")
	result := call("create_docx", docxCreateInput{Path: path, Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "original"}, {Type: "table", Rows: [][]string{{"cell"}}}}})
	if result.IsError {
		t.Fatalf("create failed: %+v", result)
	}
	encoded, _ := json.Marshal(result.StructuredContent)
	var opened docxOpenResponse
	if e := json.Unmarshal(encoded, &opened); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(opened.BrowserURL, "?format=docx") {
		t.Fatal("DOCX launch URL missing")
	}
	token := strings.TrimPrefix(opened.BrowserURL, api.browserBaseURL)
	recorder := httptest.NewRecorder()
	api.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", token, nil))
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/docx?document="+opened.Document.ID {
		t.Fatal("launch did not redirect to DOCX")
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing browser cookie")
	}
	request := func(method, route, origin string, input any) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		if input != nil {
			json.NewEncoder(&body).Encode(input)
		}
		r := httptest.NewRequest(method, route, &body)
		r.AddCookie(cookies[0])
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		api.Handler().ServeHTTP(w, r)
		return w
	}
	snap := opened.Document
	run := snap.Blocks[0].Paragraph.Runs[0]
	input := docx.ApplyInput{SessionID: snap.ID, BaseRevision: snap.Revision, Operations: []docx.Operation{{Type: "replace_run_text", TargetID: run.ID, ExpectedText: run.Text, Text: "AI saved"}}}
	if call("apply_docx_operations", input).IsError {
		t.Fatal("AI commit failed")
	}
	r := request("GET", "/api/docx", "", nil)
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if e := json.Unmarshal(r.Body.Bytes(), &snap); e != nil {
		t.Fatal(e)
	}
	if snap.Revision != 2 || snap.Blocks[0].Paragraph.Runs[0].Text != "AI saved" {
		t.Fatal("browser did not see MCP commit")
	}
	if r = request("POST", "/api/docx/operations", "", input); r.Code != 409 {
		t.Fatal("stale browser write accepted")
	}
	cell := snap.Blocks[1].Rows[0].Cells[0].Paragraphs[0].Runs[0]
	input = docx.ApplyInput{SessionID: snap.ID, BaseRevision: 2, Operations: []docx.Operation{{Type: "replace_cell_text", TargetID: cell.ID, ExpectedText: cell.Text, Text: "human saved"}}}
	if r = request("POST", "/api/docx/operations", "https://evil.example", input); r.Code != 403 {
		t.Fatal("cross-origin write accepted")
	}
	r = request("POST", "/api/docx/operations", "", input)
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	result = call("get_docx", map[string]any{})
	encoded, _ = json.Marshal(result.StructuredContent)
	json.Unmarshal(encoded, &snap)
	if snap.Revision != 3 || snap.Blocks[1].Rows[0].Cells[0].Paragraphs[0].Runs[0].Text != "human saved" {
		t.Fatal("MCP did not see human commit")
	}
	reopened, e := docx.Open(ctx, path)
	if e != nil {
		t.Fatal(e)
	}
	disk, e := reopened.Snapshot(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if disk.Blocks[0].Paragraph.Runs[0].Text != "AI saved" {
		t.Fatal("commit did not reach disk")
	}

	history := docx.HistoryInput{SessionID: snap.ID, BaseRevision: 3, Direction: "undo"}
	if r = request("POST", "/api/docx/history", "https://evil.example", history); r.Code != 403 {
		t.Fatal("cross-origin history accepted")
	}
	r = request("POST", "/api/docx/history", "", history)
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	if err := json.Unmarshal(r.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 4 || snap.Blocks[1].Rows[0].Cells[0].Paragraphs[0].Runs[0].Text != "cell" || snap.History.RedoActor != "human" {
		t.Fatalf("undo mismatch: %+v", snap)
	}
	if r = request("POST", "/api/docx/history", "", history); r.Code != 409 {
		t.Fatal("stale history accepted")
	}
	history.BaseRevision = 4
	history.Direction = "redo"
	if call("restore_docx_history", history).IsError {
		t.Fatal("MCP redo failed")
	}
	r = request("GET", "/api/docx", "", nil)
	if err := json.Unmarshal(r.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 5 || snap.Blocks[1].Rows[0].Cells[0].Paragraphs[0].Runs[0].Text != "human saved" {
		t.Fatal("browser did not see MCP redo")
	}
	history.BaseRevision = 5
	history.SessionID = "wrong-document"
	if !call("restore_docx_history", history).IsError {
		t.Fatal("foreign session history accepted")
	}
	result = call("create_docx", docxCreateInput{Path: path, Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "overwrite"}}})
	if !result.IsError {
		t.Fatal("create overwrote file")
	}
	if call("open_docx", docxOpenInput{Path: "relative.docx"}).IsError == false {
		t.Fatal("relative path accepted")
	}
	page := request("GET", "/docx", "", nil)
	if page.Code != 200 || !strings.Contains(page.Body.String(), "DOCX") {
		t.Fatal("browser entry missing")
	}
}
func TestDOCXUnauthorizedAndMalformedRequests(t *testing.T) {
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.docx")
	_, e := api.createDOCX(ctx, docxCreateInput{Path: path, Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "original"}}})
	if e != nil {
		t.Fatal(e)
	}
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, route := range []string{"/docx", "/api/docx", "/api/docx/events", "/api/docx/operations", "/api/docx/history"} {
		method := "GET"
		if strings.HasSuffix(route, "operations") || strings.HasSuffix(route, "history") {
			method = "POST"
		}
		w := httptest.NewRecorder()
		api.Handler().ServeHTTP(w, httptest.NewRequest(method, route, strings.NewReader(`{}`)))
		if w.Code != 401 {
			t.Fatalf("unauthenticated %s returned %d", route, w.Code)
		}
	}
	for _, body := range []string{`{} {}`, `{"unknown":true}`, `{`, strings.Repeat(" ", 1<<20) + `{}`} {
		r := httptest.NewRequest("POST", "/api/docx/operations", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "xlsx_session", Value: "browser-token"})
		w := httptest.NewRecorder()
		api.Handler().ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("malformed input returned %d", w.Code)
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("negative request changed document")
	}
}

func TestDOCXSSECommitAndSessionResync(t *testing.T) {
	const browserToken, mcpToken = "browser-test-credential", "mcp-test-credential"
	const beforeText, afterText, commentText = "original document text", "committed document text", "review content"
	api := NewWithTokens(nil, browserToken, mcpToken)
	defer api.Close()
	path := filepath.Join(t.TempDir(), "events.docx")
	snapshot, err := api.createDOCX(context.Background(), docxCreateInput{Path: path, Blocks: []docx.InitialBlock{{Type: "paragraph", Text: beforeText}}})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(api.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/docx/events?session="+snapshot.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.AddCookie(&http.Cookie{Name: browserSessionCookieName(request.Host), Value: browserToken})
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", response.StatusCode)
	}
	run := snapshot.Blocks[0].Paragraph.Runs[0]
	_, err = api.applyDOCX(ctx, docx.ApplyInput{SessionID: snapshot.ID, BaseRevision: 1, Operations: []docx.Operation{{Type: "replace_run_text", TargetID: run.ID, ExpectedText: run.Text, Text: afterText}}}, "ai")
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(response.Body)
	readEvent := func() docx.Event {
		t.Helper()
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data: "); ok {
				for _, private := range []string{browserToken, mcpToken, beforeText, afterText, commentText} {
					if strings.Contains(data, private) {
						t.Fatal("DOCX activity must omit file contents and credentials")
					}
				}
				var event docx.Event
				if err := json.Unmarshal([]byte(data), &event); err != nil {
					t.Fatal(err)
				}
				return event
			}
		}
		t.Fatalf("no DOCX SSE event: %v", scanner.Err())
		return docx.Event{}
	}
	commit := readEvent()
	if commit.Type != "docx.committed" || commit.Sequence != 1 || commit.Revision != 2 || commit.Actor != "ai" || !commit.TextOnly || commit.HistoryDirection != "" {
		t.Fatalf("invalid commit event: %+v", commit)
	}
	for _, step := range []struct {
		direction string
		actor     string
		base      uint64
	}{
		{"undo", "human", 2},
		{"redo", "ai", 3},
	} {
		input := docx.HistoryInput{SessionID: snapshot.ID, BaseRevision: step.base, Direction: step.direction}
		current, err := api.restoreDOCX(ctx, input, step.actor)
		if err != nil {
			t.Fatal(err)
		}
		snapshot = current
		event := readEvent()
		if event.Type != "docx.committed" || event.Sequence != step.base || event.Revision != step.base+1 ||
			event.Actor != step.actor || event.HistoryDirection != step.direction || event.TextOnly {
			t.Fatalf("invalid history event: %+v", event)
		}
	}
	commented, err := api.applyDOCX(ctx, docx.ApplyInput{
		SessionID: snapshot.ID, BaseRevision: snapshot.Revision,
		Operations: []docx.Operation{{
			Type: "add_comment", TargetID: snapshot.Blocks[0].ID, Comment: &docx.CommentEdit{Text: commentText},
		}},
	}, "human")
	if err != nil || len(commented.Comments) != 1 || commented.Comments[0].Text != commentText {
		t.Fatalf("verified document snapshot did not carry its comment: %v", err)
	}
	if event := readEvent(); event.Type != "docx.committed" || event.Revision != commented.Revision || event.Actor != "human" {
		t.Fatalf("comment commit did not produce the expected activity event: %+v", event)
	}
	switchedPath := filepath.Join(t.TempDir(), "switched.docx")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(switchedPath, content, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = api.OpenDOCX(ctx, switchedPath); err != nil {
		t.Fatal(err)
	}
	if event := readEvent(); event.Type != "docx.reload" || event.HistoryDirection != "" {
		t.Fatalf("session switch did not resync: %+v", event)
	}
}

func TestDOCXParagraphPlanThroughMCPAndHTTP(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "paragraphs.docx")
	_, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "before"}})
	if err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	if _, err := api.OpenDOCX(ctx, path); err != nil {
		t.Fatal(err)
	}
	initial, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := initial.Blocks[0].Paragraph
	input := docx.ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []docx.Operation{{Type: "replace_paragraphs", TargetID: p.ID, EndTargetID: p.ID, ExpectedText: "before", Paragraphs: []docx.ParagraphContent{
		{SourceID: p.ID, Runs: []docx.RunContent{{SourceID: p.Runs[0].ID, Text: "first"}}},
		{SourceID: p.ID, Runs: []docx.RunContent{{SourceID: p.Runs[0].ID, Text: "second"}}},
	}}}}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: input})
	if err != nil || result.IsError {
		t.Fatalf("MCP paragraph edit: %v %+v", err, result)
	}
	// The authenticated HTTP read observes the same revision and actual structure.
	req := httptest.NewRequest("GET", "/api/docx", nil)
	req.AddCookie(&http.Cookie{Name: browserSessionCookieName(req.Host), Value: api.browserToken})
	recorder := httptest.NewRecorder()
	api.Handler().ServeHTTP(recorder, req)
	if recorder.Code != 200 {
		t.Fatal(recorder.Body.String())
	}
	var after docx.Snapshot
	if err := json.Unmarshal(recorder.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if after.Revision != initial.Revision+1 || len(after.Blocks) != 2 || after.Blocks[1].Paragraph.Runs[0].Text != "second" {
		t.Fatal("HTTP did not observe structured MCP commit")
	}
}

func TestDOCXMCPStyleDefinitionAndApplicationWithoutTextFields(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	path := filepath.Join(t.TempDir(), "styles.docx")
	opened, err := api.createDOCX(ctx, docxCreateInput{Path: path, Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "heading"}}})
	if err != nil {
		t.Fatal(err)
	}
	p := opened.Blocks[0].Paragraph
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: map[string]any{"sessionId": opened.ID, "baseRevision": opened.Revision, "operations": []any{
		map[string]any{"type": "define_style", "styleDefinition": map[string]any{"id": "CustomHeading", "name": "제목", "kind": "paragraph", "nextStyleId": "Body", "run": map[string]any{"bold": true}}},
		map[string]any{"type": "define_style", "styleDefinition": map[string]any{"id": "Body", "name": "본문", "kind": "paragraph"}},
		map[string]any{"type": "replace_paragraphs", "targetId": p.ID, "endTargetId": p.ID, "expectedText": "heading", "paragraphs": []any{map[string]any{"sourceId": p.ID, "format": map[string]any{"styleId": "CustomHeading"}, "runs": []any{map[string]any{"sourceId": p.Runs[0].ID, "text": "heading"}}}}},
	}}})
	if err != nil || result.IsError {
		t.Fatalf("MCP style batch failed: %+v %v", result, err)
	}
	snapshot, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 2 || !snapshot.Blocks[0].Paragraph.Runs[0].Bold || snapshot.Blocks[0].Paragraph.StyleID != "CustomHeading" {
		t.Fatal("MCP style batch was not shared", snapshot)
	}
	for _, style := range snapshot.Styles {
		if style.ID == "CustomHeading" && style.NextStyleID == "Body" && style.Following != nil && style.Following.ID == "Body" {
			return
		}
	}
	t.Fatal("MCP following paragraph style did not reach the snapshot", snapshot.Styles)
}

func TestDOCXSectionSettingsThroughMCPAndHTTP(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	opened, err := api.createDOCX(ctx, docxCreateInput{Path: filepath.Join(t.TempDir(), "sections.docx"), Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "content"}}})
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	section := map[string]any{
		"width": 16838, "height": 11906, "orientation": "landscape", "columns": 2,
		"pageNumberStart": 25, "pageNumberFormat": "upperRoman", "headerDistance": 480, "footerDistance": 0,
	}
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: map[string]any{
		"sessionId": opened.ID, "baseRevision": opened.Revision,
		"operations": []any{map[string]any{"type": "update_section", "sectionId": opened.Sections[0].ID, "section": section}},
	}})
	if err != nil || result.IsError {
		t.Fatalf("section MCP: %v %+v", err, result)
	}
	req := httptest.NewRequest("GET", "/api/docx", nil)
	req.AddCookie(&http.Cookie{Name: browserSessionCookieName(req.Host), Value: api.browserToken})
	recorder := httptest.NewRecorder()
	api.Handler().ServeHTTP(recorder, req)
	var after docx.Snapshot
	if err := json.Unmarshal(recorder.Body.Bytes(), &after); err != nil || recorder.Code != 200 {
		t.Fatalf("HTTP read: %s", recorder.Body.String())
	}
	if after.Revision != opened.Revision+1 || after.Sections[0].Columns != 2 || after.Sections[0].Page.Width != 16838 || after.Blocks[0].Paragraph.Runs[0].Text != "content" {
		t.Fatal("section settings not shared", after)
	}
	if n := after.Sections[0]; n.PageNumberStart == nil || *n.PageNumberStart != 25 || n.PageNumberFormat != "upperRoman" {
		t.Fatal("section numbering not shared", n)
	}
	if n := after.Sections[0]; n.HeaderDistance == nil || *n.HeaderDistance != 480 || n.FooterDistance == nil || *n.FooterDistance != 0 {
		t.Fatal("section header and footer distances not shared", n)
	}
}

func TestDOCXMCPHeaderAndFooterContracts(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	opened, err := api.createDOCX(ctx, docxCreateInput{Path: filepath.Join(t.TempDir(), "headers.docx"), Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "body"}}})
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: map[string]any{"sessionId": opened.ID, "baseRevision": opened.Revision, "operations": []any{map[string]any{"type": "update_section", "sectionId": opened.Sections[0].ID, "section": map[string]any{"firstPage": true, "headerFooters": []any{map[string]any{"kind": "header", "variant": "first", "text": "title header"}, map[string]any{"kind": "footer", "variant": "default", "text": "footer"}}}}}}})
	if err != nil || result.IsError {
		t.Fatalf("header MCP: %v %+v", err, result)
	}
	snapshot, err := api.docxSnapshot(ctx)
	if err != nil || !snapshot.Sections[0].FirstPage {
		t.Fatal("first page flag missing", err)
	}
	found := false
	for _, info := range snapshot.Sections[0].HeaderFooters {
		if info.Kind == "header" && info.Variant == "first" && info.Text == "title header" && info.Editable {
			found = true
		}
	}
	if !found || snapshot.Blocks[0].Paragraph.Runs[0].Text != "body" {
		t.Fatal("header metadata mismatch", snapshot)
	}
}

func TestDOCXPictureRequiresSessionAndCurrentRevision(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	opened, err := api.createDOCX(ctx, docxCreateInput{Path: filepath.Join(t.TempDir(), "picture.docx"), Blocks: []docx.InitialBlock{{Type: "paragraph", Text: "body"}}})
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err = png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: map[string]any{
		"sessionId": opened.ID, "baseRevision": opened.Revision, "operations": []any{map[string]any{
			"type": "update_image", "targetId": opened.Blocks[0].ID, "image": map[string]any{"action": "insert", "base64": base64.StdEncoding.EncodeToString(raw.Bytes())},
		}},
	}})
	if err != nil || result.IsError {
		t.Fatalf("MCP picture: %v %+v", err, result)
	}
	snapshot, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := snapshot.Blocks[0].Paragraph.Runs[1].ID
	request := func(id string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/docx/picture?id="+url.QueryEscape(id), nil)
		if auth {
			req.AddCookie(&http.Cookie{Name: browserSessionCookieName(req.Host), Value: api.browserToken})
		}
		r := httptest.NewRecorder()
		api.Handler().ServeHTTP(r, req)
		return r
	}
	if response := request(id, false); response.Code != 401 {
		t.Fatalf("unauthenticated image: %d", response.Code)
	}
	if response := request(id, true); response.Code != 200 || response.Header().Get("Content-Type") != "image/png" || !bytes.Equal(raw.Bytes(), response.Body.Bytes()) {
		t.Fatalf("picture response: %d %s", response.Code, response.Header().Get("Content-Type"))
	}
	if response := request(opened.Blocks[0].Paragraph.Runs[0].ID, true); response.Code != 404 {
		t.Fatalf("stale picture: %d", response.Code)
	}
}

func TestDOCXMCPListsSupportedOperationFamilies(t *testing.T) {
	ctx := context.Background()
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	client := docxClient(t, api)
	result, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range result.Tools {
		if tool.Name != "apply_docx_operations" {
			continue
		}
		for _, term := range []string{"baseRevision", "upperLetter", "NUMPAGES", "resolve_comment", "track_run_text", "track_paragraph_merge"} {
			if !strings.Contains(tool.Description, term) {
				t.Fatalf("DOCX tool description omits %q", term)
			}
		}
		return
	}
	t.Fatal("DOCX operations tool is missing from the MCP list")
}

func TestDOCXMCPResizesInlineLine(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "line.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	apply := func(view docx.Snapshot, operation docx.Operation) docx.Snapshot {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []docx.Operation{operation}}})
		if err != nil || result.IsError {
			t.Fatalf("MCP line operation: %v %+v", err, result)
		}
		next, err := api.docxSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	inserted := apply(initial, docx.Operation{Type: "insert_line", TargetID: initial.Blocks[0].ID, LineSize: &docx.LineSizeEdit{WidthEMU: 1270000, HeightEMU: 635000}})
	line := inserted.Blocks[0].Paragraph.Runs[1]
	want := docx.LineSizeEdit{WidthEMU: 1524000, HeightEMU: 635000}
	updated := apply(inserted, docx.Operation{Type: "resize_line", TargetID: line.ID, LineSize: &want})
	got := updated.Blocks[0].Paragraph.Runs[1].Object
	if got == nil || got.Line == nil || got.Line.LineSizeEdit != want || updated.Revision != initial.Revision+2 {
		t.Fatal("line resize was not reflected in shared session")
	}
	if !got.DeleteEditable {
		t.Fatal("resized line lost deletion capability")
	}
	deleted := apply(updated, docx.Operation{Type: "delete_line", TargetID: updated.Blocks[0].Paragraph.Runs[1].ID})
	if len(deleted.Blocks[0].Paragraph.Runs) != 1 || deleted.Revision != initial.Revision+3 {
		t.Fatal("line deletion was not reflected in shared session")
	}
}

func TestDOCXMCPInsertsPlainContentControl(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "controls.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{
		SessionID: initial.ID, BaseRevision: initial.Revision,
		Operations: []docx.Operation{{Type: "insert_control_text", TargetID: initial.Blocks[0].ID, Text: "Control value"}},
	}})
	if err != nil || result.IsError {
		t.Fatalf("MCP content control insertion: %v %+v", err, result)
	}
	after, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runs := after.Blocks[0].Paragraph.Runs
	if after.Revision != initial.Revision+1 || len(runs) != 2 || runs[0].Text != "Prefix" ||
		runs[1].Object == nil || runs[1].Object.Kind != "control" || runs[1].Object.Text != "Control value" || !runs[1].Object.Editable {
		t.Fatal("shared DOCX session did not expose the inserted control")
	}
}

func TestDOCXMCPInsertsDateControl(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "date.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{
		SessionID: initial.ID, BaseRevision: initial.Revision,
		Operations: []docx.Operation{{Type: "insert_control_date", TargetID: initial.Blocks[0].ID, Text: "2032-02-29"}},
	}})
	if err != nil || result.IsError {
		t.Fatalf("MCP date insertion: %v %+v", err, result)
	}
	after, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runs := after.Blocks[0].Paragraph.Runs
	if after.Revision != initial.Revision+1 || len(runs) != 2 || runs[1].Object == nil || runs[1].Object.DateControl == nil || runs[1].Object.DateControl.Value != "2032-02-29" {
		t.Fatal("shared session did not expose inserted date")
	}
}

func TestDOCXMCPUpdatesDropdownSelection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "choices.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "choice-marker"}}); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(original), int64(len(original)))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for _, part := range reader.File {
		input, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		payload, err := io.ReadAll(input)
		input.Close()
		if err != nil {
			t.Fatal(err)
		}
		if part.Name == "word/document.xml" {
			control := `<w:sdt><w:sdtPr><w:id w:val="42"/><w:dropDownList w:lastValue="a"><w:listItem w:displayText="First" w:value="a"/><w:listItem w:displayText="Second" w:value="b"/></w:dropDownList></w:sdtPr><w:sdtContent><w:r><w:t>First</w:t></w:r></w:sdtContent></w:sdt>`
			raw := string(payload)
			start := strings.Index(raw, "<w:r>")
			end := strings.Index(raw, "</w:r>")
			if start < 0 || end < start || !strings.Contains(raw[start:end], "choice-marker") {
				t.Fatal("missing synthetic marker")
			}
			payload = []byte(raw[:start] + control + raw[end+len("</w:r>"):])
		}
		entry, err := writer.Create(part.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(payload); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	run := initial.Blocks[0].Paragraph.Runs[0]
	if run.Object == nil || run.Object.ChoiceControl == nil {
		t.Fatal("missing dropdown projection")
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []docx.Operation{{Type: "update_control_choice", TargetID: run.ID, ExpectedText: "First", Text: "Second"}}}})
	if err != nil || result.IsError {
		t.Fatalf("MCP dropdown edit: %v %+v", err, result)
	}
	next, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := next.Blocks[0].Paragraph.Runs[0].Object; got == nil || got.ChoiceControl == nil || got.ChoiceControl.Value != "Second" || next.Revision != initial.Revision+1 {
		t.Fatal("dropdown selection not committed")
	}
}

func TestDOCXMCPInsertsDropdownChoice(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "new-choice.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{SessionID: initial.ID, BaseRevision: initial.Revision, Operations: []docx.Operation{{Type: "insert_control_choice", TargetID: initial.Blocks[0].ID, Text: "Second", ChoiceOptions: []docx.ControlChoiceOption{{Label: "First", Value: "a"}, {Label: "Second", Value: "b"}}}}}})
	if err != nil || result.IsError {
		t.Fatalf("MCP dropdown insertion: %v %+v", err, result)
	}
	next, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := next.Blocks[0].Paragraph.Runs[1].Object; got == nil || got.ChoiceControl == nil || got.ChoiceControl.Value != "Second" || next.Revision != initial.Revision+1 {
		t.Fatal("dropdown insertion not committed")
	}
}

func TestDOCXMCPDefinesCompoundNumbering(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "outline.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Parent"}, {Type: "paragraph", Text: "Child"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	p, q := initial.Blocks[0].Paragraph, initial.Blocks[1].Paragraph
	result, err := docxClient(t, api).CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{
		SessionID: initial.ID, BaseRevision: initial.Revision,
		Operations: []docx.Operation{
			{Type: "define_list", ListDefinition: &docx.ListDefinition{Key: "outline", Kind: "decimal", Start: 3, Compound: true}},
			{Type: "replace_paragraphs", TargetID: p.ID, EndTargetID: q.ID, ExpectedText: "Parent\nChild",
				Paragraphs: []docx.ParagraphContent{
					{SourceID: p.ID, Format: &docx.ParagraphFormat{List: &docx.ParagraphList{Key: "outline"}}, Runs: []docx.RunContent{{SourceID: p.Runs[0].ID, Text: "Parent"}}},
					{SourceID: q.ID, Format: &docx.ParagraphFormat{List: &docx.ParagraphList{Key: "outline", Level: 1}}, Runs: []docx.RunContent{{SourceID: q.Runs[0].ID, Text: "Child"}}},
				}},
		},
	}})
	if err != nil || result.IsError {
		t.Fatalf("MCP compound list: %v %+v", err, result)
	}
	after, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != initial.Revision+1 ||
		after.Blocks[0].Paragraph.ListLabel != "3." || after.Blocks[1].Paragraph.ListLabel != "3.1." {
		t.Fatal("the shared DOCX session did not expose the compound list")
	}
}

func TestDOCXMCPTracksAndRejectsParagraphAlignment(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "alignment.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Aligned paragraph"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	apply := func(snapshot docx.Snapshot, operation docx.Operation) {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{
			SessionID: snapshot.ID, BaseRevision: snapshot.Revision, Operations: []docx.Operation{operation},
		}})
		if err != nil || result.IsError {
			t.Fatalf("MCP %s: %v %+v", operation.Type, err, result)
		}
	}
	apply(initial, docx.Operation{Type: "track_paragraph_alignment", TargetID: initial.Blocks[0].ID, Alignment: "center"})
	pending, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	paragraph := pending.Blocks[0].Paragraph
	if paragraph.AlignmentRevision == nil || !paragraph.AlignmentRevision.Editable || paragraph.Layout.Align != "center" {
		t.Fatal("shared DOCX session did not expose tracked alignment")
	}
	apply(pending, docx.Operation{Type: "reject_revision", TargetID: paragraph.ID})
	final, err := api.docxSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if final.Revision != initial.Revision+2 || final.TrackedChanges || final.Blocks[0].Paragraph.Layout != nil {
		t.Fatal("shared DOCX session did not restore the original alignment")
	}
}

func TestDOCXMCPNestedMathLeaf(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	apply := func(view docx.Snapshot, id string, math docx.MathEdit) docx.Snapshot {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: docx.ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []docx.Operation{{Type: "update_math", TargetID: id, Math: &math}}}})
		if err != nil || result.IsError {
			t.Fatalf("MCP nested math: %v %+v", err, result)
		}
		next, err := api.docxSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	inserted := apply(initial, initial.Blocks[0].ID, docx.MathEdit{Action: "insert_nested", Nested: &docx.MathNested{Kind: "fraction_root_denominator", Numerator: "a", Denominator: "b"}})
	updated := apply(inserted, inserted.Blocks[0].Paragraph.Runs[1].ID, docx.MathEdit{Action: "edit_nested_leaf", NestedLeaf: &docx.MathNestedLeafEdit{Leaf: "denominator", ExpectedText: "b", Text: "c"}})
	if got := updated.Blocks[0].Paragraph.Runs[1].Object; got == nil || got.NestedMath == nil || got.NestedMath.Denominator != "c" || got.NestedMath.Kind != "fraction_root_denominator" || updated.Revision != initial.Revision+2 {
		t.Fatal("nested math was not committed")
	}
}

func TestDOCXMCPInsertsMatrixAndEditsAddressedCell(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "matrix.docx")
	if _, err := docx.Create(ctx, path, []docx.InitialBlock{{Type: "paragraph", Text: "Matrix prefix"}}); err != nil {
		t.Fatal(err)
	}
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	initial, err := api.OpenDOCX(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	client := docxClient(t, api)
	apply := func(snapshot docx.Snapshot, id string, math map[string]any) docx.Snapshot {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "apply_docx_operations", Arguments: map[string]any{
			"sessionId": snapshot.ID, "baseRevision": snapshot.Revision, "operations": []any{
				map[string]any{"type": "update_math", "targetId": id, "math": math},
			},
		}})
		if err != nil || result.IsError {
			t.Fatalf("MCP matrix operation: %v %+v", err, result)
		}
		next, err := api.docxSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	saved := apply(initial, initial.Blocks[0].ID, map[string]any{
		"action": "insert_matrix", "matrix": [][]string{{"11", "22", "23", "24"}, {"33", "44", "45", "46"}, {"51", "52", "53", "54"}},
	})
	matrix := saved.Blocks[0].Paragraph.Runs[1]
	if matrix.Object == nil || !matrix.Object.Editable || matrix.Object.Matrix == nil {
		t.Fatal("inserted matrix is not addressable")
	}
	updated := apply(saved, matrix.ID, map[string]any{
		"action": "edit_matrix_cell", "matrixCell": map[string]any{
			"row": 3, "column": 4, "expectedText": "54", "text": "55",
		},
	})
	got := updated.Blocks[0].Paragraph.Runs[1].Object
	if got == nil || !reflect.DeepEqual(got.Matrix, [][]string{{"11", "22", "23", "24"}, {"33", "44", "45", "46"}, {"51", "52", "53", "55"}}) ||
		updated.Revision != initial.Revision+2 {
		t.Fatal("MCP commit did not update just the addressed matrix cell", got)
	}
	inserted := apply(updated, updated.Blocks[0].Paragraph.Runs[1].ID, map[string]any{"action": "edit_matrix_axis", "matrixAxis": map[string]any{"axis": "row", "mode": "insert", "index": 2, "values": []string{"a", "b", "c", "d"}}})
	deleted := apply(inserted, inserted.Blocks[0].Paragraph.Runs[1].ID, map[string]any{"action": "edit_matrix_axis", "matrixAxis": map[string]any{"axis": "column", "mode": "delete", "index": 4, "values": []string{"24", "d", "46", "55"}}})
	if got := deleted.Blocks[0].Paragraph.Runs[1].Object; got == nil || !reflect.DeepEqual(got.Matrix, [][]string{{"11", "22", "23"}, {"a", "b", "c"}, {"33", "44", "45"}, {"51", "52", "53"}}) || deleted.Revision != initial.Revision+4 {
		t.Fatal("MCP axis edits failed", got)
	}
}
