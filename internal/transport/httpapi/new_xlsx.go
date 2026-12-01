package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

func (s *Server) newXLSX(w http.ResponseWriter, r *http.Request) {
	if s.scoped {
		http.NotFound(w, r)
		return
	}
	input, err := readNewDocumentName(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name, err := documentName(input, ".xlsx")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	if err := s.checkDocumentLimit(); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err := s.checkDocumentName(name); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	dir, err := os.MkdirTemp("", "document-workspace-new-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("새 문서의 작업 복사본을 준비하지 못했습니다"))
		return
	}
	retained := false
	defer func() {
		if !retained {
			_ = os.RemoveAll(dir)
		}
	}()
	opened, _, err := s.createWorkbook(r.Context(), filepath.Join(dir, name), dir, "new")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("새 통합 문서의 작업 복사본을 만들지 못했습니다"))
		return
	}
	retained = true
	writeJSON(w, http.StatusCreated, opened)
}

// Callers hold openMu and check capacity before creating a file.
func (s *Server) createWorkbook(ctx context.Context, path string, cleanupDirs ...string) (*openedDocument, xlsx.Snapshot, error) {
	// If an open workbook's file was deleted elsewhere, it still owns its
	// session identity until its tab is closed.
	target := filepath.Clean(path)
	if dir, err := canonicalDocumentPath(filepath.Dir(target)); err == nil {
		if s.documentAtPath(filepath.Join(dir, filepath.Base(target))) != nil {
			return nil, xlsx.Snapshot{}, fmt.Errorf("destination belongs to an open document; close it before creating a new workbook")
		}
	}
	workbook, err := xlsx.Create(ctx, path)
	if err != nil {
		return nil, xlsx.Snapshot{}, err
	}
	opened, err := s.registerDocument(workbook.SourcePath(), workbook, nil, cleanupDirs...)
	if err != nil {
		_ = workbook.Close()
		return nil, xlsx.Snapshot{}, err
	}
	s.sessionMu.Lock()
	s.session = workbook
	s.sessionMu.Unlock()
	return opened, workbook.Snapshot(), nil
}

type createWorkbookInput struct {
	Path string `json:"path" jsonschema:"New absolute .xlsx destination. Existing files are never overwritten."`
}

func (s *Server) addCreateWorkbookTool(server *mcp.Server) {
	falseHint := false
	mcp.AddTool(server, &mcp.Tool{
		Name:        "create_workbook",
		Title:       "XLSX 생성",
		Description: "Create and open a blank XLSX workbook with one worksheet at a new absolute path. Existing files are never overwritten. Open the returned browserUrl when available.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &falseHint, OpenWorldHint: &falseHint},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input createWorkbookInput) (*mcp.CallToolResult, openWorkbookResponse, error) {
		if s.scoped {
			return nil, openWorkbookResponse{}, fmt.Errorf("create files through the workspace endpoint")
		}
		s.openMu.Lock()
		defer s.openMu.Unlock()
		if err := s.checkDocumentLimit(); err != nil {
			return nil, openWorkbookResponse{}, err
		}
		_, snapshot, err := s.createWorkbook(ctx, input.Path)
		if err != nil {
			return nil, openWorkbookResponse{}, err
		}
		// The file is already committed. A launch token failure must not turn a
		// successful create into an error that invites retrying the write.
		browserURL, _ := s.issueBrowserLaunchURL()
		if browserURL != "" {
			browserURL += "?document=" + snapshot.ID
		}
		return nil, openWorkbookResponse{
			ID:         snapshot.ID,
			Name:       snapshot.Name,
			Sheets:     snapshot.Sheets,
			Revision:   snapshot.Revision,
			BrowserURL: browserURL,
		}, nil
	})
}
