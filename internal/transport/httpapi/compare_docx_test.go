package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/qtaghdi/foloom/internal/formats/docx"
)

func TestCompareDOCXRegistersIndependentReviewAtCommittedRevisions(t *testing.T) {
	api := NewWithTokens(nil, "browser-token", "mcp-token")
	defer api.Close()
	request := documentWorkspaceRequest(t, api)
	root := t.TempDir()
	makeSource := func(name, text string) (openedDocument, []byte) {
		path := filepath.Join(root, name)
		if _, err := docx.Create(context.Background(), path, []docx.InitialBlock{{Type: "paragraph", Text: text}}); err != nil {
			t.Fatal(err)
		}
		open := request("POST", "/api/documents", "", map[string]string{"path": path}, true)
		var source openedDocument
		if open.Code != 200 || json.Unmarshal(open.Body.Bytes(), &source) != nil {
			t.Fatal(open.Code, open.Body.String())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return source, data
	}
	before, beforeFile := makeSource("before.docx", "before")
	after, afterFile := makeSource("after.docx", "after")
	input := compareDOCXInput{
		Original: savedFileInput{SessionID: before.ID, BaseRevision: 1},
		Revised:  savedFileInput{SessionID: after.ID, BaseRevision: 2},
		Name:     "review",
	}
	call := func() *http.Response {
		response := request("POST", "/api/documents/compare-docx", "", input, true)
		return response.Result()
	}
	rejected := call()
	if rejected.StatusCode != 409 {
		t.Fatal("stale revised source was accepted", rejected.StatusCode)
	}
	rejected.Body.Close()
	input.Revised.BaseRevision = 1
	response := call()
	defer response.Body.Close()
	var review compareDOCXResponse
	if response.StatusCode != 201 || json.NewDecoder(response.Body).Decode(&review) != nil {
		t.Fatal("comparison failed", response.StatusCode)
	}
	if review.Document.ID == before.ID || review.Document.ID == after.ID || review.Report.Changed != 1 || review.Document.Origin != "copy" {
		t.Fatalf("unexpected review result %+v", review)
	}
	reviewID := review.Document.ID
	download := request("GET", "/api/download?document="+reviewID+"&session="+reviewID+"&revision=1", "", nil, true)
	if download.Code != 200 || bytes.Equal(download.Body.Bytes(), beforeFile) || bytes.Equal(download.Body.Bytes(), afterFile) {
		t.Fatal("review download lost changes", download.Code)
	}
	for name, expected := range map[string][]byte{"before.docx": beforeFile, "after.docx": afterFile} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !bytes.Equal(data, expected) {
			t.Fatal("source file changed", name, err)
		}
	}
}
