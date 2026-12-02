package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/pptx"
)

type presentationWrite struct {
	DocumentID   string           `json:"documentId" jsonschema:"Exact presentation ID returned by open_pptx or create_pptx"`
	BaseRevision int              `json:"baseRevision" jsonschema:"Current presentation revision"`
	Operations   []pptx.Operation `json:"operations" jsonschema:"Operations include either 1-based slide/run and exact expectedText, slide/object with exact expected geometry in EMU, order as a complete 1-based permutation, one structure append/delete operation, or one slide/authoring operation"`
}

type presentationHistoryRequest struct {
	DocumentID   string `json:"documentId" jsonschema:"Exact presentation ID"`
	BaseRevision int    `json:"baseRevision" jsonschema:"Current presentation revision"`
	Direction    string `json:"direction" jsonschema:"undo or redo"`
}

func (s *Server) registerPresentation(session *pptx.Session, cleanupDirs ...string) (*openedDocument, error) {
	child := &Server{presentation: session, scoped: true, browserToken: s.browserToken, mcpToken: s.mcpToken, mux: http.NewServeMux()}
	opened := &openedDocument{ID: session.ID(), Name: filepath.Base(session.Path()), Kind: "pptx"}
	registered, err := s.registerDocumentServer(session.Path(), child, opened, cleanupDirs...)
	if err != nil || registered != opened {
		session.Close()
	}
	return registered, err
}

func (s *Server) OpenPPTX(ctx context.Context, path string, create bool) (pptx.Snapshot, error) {
	s.openMu.Lock()
	defer s.openMu.Unlock()
	if s.scoped {
		return pptx.Snapshot{}, fmt.Errorf("open the presentation in the workspace")
	}
	if !create {
		if retained := s.findDocument(path); retained != nil && retained.Kind == "pptx" {
			return retained.server.presentation.Snapshot()
		}
	}
	if err := s.checkDocumentLimit(); err != nil {
		return pptx.Snapshot{}, err
	}
	var opened *openedDocument
	var err error
	if create {
		var session *pptx.Session
		session, err = pptx.Create(ctx, path)
		if err == nil {
			opened, err = s.registerPresentation(session)
		}
	} else {
		if !strings.EqualFold(filepath.Ext(path), ".pptx") {
			return pptx.Snapshot{}, fmt.Errorf("PPTX 파일 경로를 입력하세요")
		}
		path, err = canonicalDocumentPath(path)
		if err == nil && !strings.EqualFold(filepath.Ext(path), ".pptx") {
			return pptx.Snapshot{}, fmt.Errorf("PPTX 파일 경로를 입력하세요")
		}
		if err == nil {
			opened, err = s.openDocumentPath(ctx, path)
		}
	}
	if err != nil {
		return pptx.Snapshot{}, err
	}
	return opened.server.presentation.Snapshot()
}

func (s *Server) acquirePresentation(id string) (*pptx.Session, func(), error) {
	s.sessionMu.RLock()
	if s.scoped && s.presentation != nil && s.presentation.ID() == id {
		return s.presentation, s.sessionMu.RUnlock, nil
	}
	opened := s.documents[id]
	if opened != nil && opened.Kind == "pptx" {
		return opened.server.presentation, s.sessionMu.RUnlock, nil
	}
	s.sessionMu.RUnlock()
	return nil, func() {}, fmt.Errorf("프레젠테이션을 열고 문서 ID를 확인하세요")
}

func (s *Server) presentationRoutes() {
	s.mux.HandleFunc("GET /pptx", s.presentationPage)
	s.mux.Handle("GET /api/pptx", s.requireSession(http.HandlerFunc(s.getPresentation)))
	s.mux.Handle("GET /api/pptx/picture", s.requireSession(http.HandlerFunc(s.presentationPicture)))
	s.mux.Handle("POST /api/pptx/operations", s.requireSession(http.HandlerFunc(s.writePresentation)))
	s.mux.Handle("POST /api/pptx/history", s.requireSession(http.HandlerFunc(s.restorePresentationHistory)))
}

func (s *Server) presentationPage(w http.ResponseWriter, r *http.Request) {
	if !s.validSessionCookie(r) {
		http.Error(w, "폴룸 작업 공간에서 열어 주세요", http.StatusUnauthorized)
		return
	}
	body, err := staticFS.ReadFile("static/pptx.html")
	if err != nil {
		http.Error(w, "UI unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(body)
}

func (s *Server) getPresentation(w http.ResponseWriter, r *http.Request) {
	session, release, err := s.acquirePresentation(r.URL.Query().Get("document"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	defer release()
	snapshot, err := session.Snapshot()
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) writePresentation(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var input presentationWrite
	if err := decodePresentationRequest(w, r, &input, 1<<20); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if input.DocumentID != r.URL.Query().Get("document") {
		writeError(w, http.StatusBadRequest, fmt.Errorf("문서 ID가 일치하지 않습니다"))
		return
	}
	session, release, err := s.acquirePresentation(input.DocumentID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	defer release()
	snapshot, err := session.Apply(r.Context(), input.BaseRevision, input.Operations)
	writePresentationResult(w, snapshot, err)
}

func (s *Server) restorePresentationHistory(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var input presentationHistoryRequest
	if err := decodePresentationRequest(w, r, &input, 4<<10); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if input.DocumentID != r.URL.Query().Get("document") {
		writeError(w, http.StatusBadRequest, fmt.Errorf("문서 ID가 일치하지 않습니다"))
		return
	}
	session, release, err := s.acquirePresentation(input.DocumentID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	defer release()
	snapshot, err := session.RestoreHistory(r.Context(), input.BaseRevision, input.Direction)
	writePresentationResult(w, snapshot, err)
}

func writePresentationResult(w http.ResponseWriter, snapshot pptx.Snapshot, err error) {
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, pptx.ErrConflict) {
			status = http.StatusConflict
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func decodePresentationRequest(w http.ResponseWriter, r *http.Request, input any, limit int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return fmt.Errorf("프레젠테이션 요청을 확인하세요")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("프레젠테이션 요청 하나를 보내세요")
	}
	return nil
}

func (s *Server) newPresentation(w http.ResponseWriter, r *http.Request) {
	if s.scoped {
		http.NotFound(w, r)
		return
	}
	input, err := readNewDocumentName(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name, err := documentName(input, ".pptx")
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
	dir, err := os.MkdirTemp("", "foloom-pptx-new-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("작업 복사본을 준비할 수 없습니다"))
		return
	}
	session, err := pptx.Create(r.Context(), filepath.Join(dir, name))
	if err == nil {
		var opened *openedDocument
		opened, err = s.registerPresentation(session, dir, "new")
		if err == nil {
			writeJSON(w, http.StatusCreated, opened)
			return
		}
	}
	_ = os.RemoveAll(dir)
	writeError(w, http.StatusBadRequest, fmt.Errorf("새 프레젠테이션의 작업 복사본을 만들지 못했습니다"))
}

type presentationPath struct {
	Path string `json:"path" jsonschema:"Absolute local .pptx path"`
}
type presentationTarget struct {
	DocumentID string `json:"documentId" jsonschema:"Exact presentation ID"`
}
type presentationOpen struct {
	pptx.Snapshot
	BrowserURL string `json:"browserUrl,omitempty"`
}

func (s *Server) addPresentationTools(server *mcp.Server) {
	open := func(name, description string, create bool) {
		mcp.AddTool(server, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, input presentationPath) (*mcp.CallToolResult, presentationOpen, error) {
			result, err := s.OpenPPTX(ctx, input.Path, create)
			if err != nil {
				return nil, presentationOpen{}, err
			}
			link, err := s.issueBrowserLaunchURL()
			if err != nil {
				return nil, presentationOpen{}, err
			}
			if link != "" {
				link += "?format=pptx&document=" + result.ID
			}
			return nil, presentationOpen{Snapshot: result, BrowserURL: link}, nil
		})
	}
	open("open_pptx", "Open a local PPTX and inspect its supported plain text runs.", false)
	open("create_pptx", "Create a PPTX with one slide and two editable text placeholders. The destination must not exist.", true)
	mcp.AddTool(server, &mcp.Tool{Name: "get_pptx", Description: "Read editable PPTX slides, object geometry, undo and redo availability and the current revision.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(_ context.Context, _ *mcp.CallToolRequest, input presentationTarget) (*mcp.CallToolResult, pptx.Snapshot, error) {
		session, release, err := s.acquirePresentation(input.DocumentID)
		if err != nil {
			return nil, pptx.Snapshot{}, err
		}
		defer release()
		result, err := session.Snapshot()
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "apply_pptx_operations", Description: "Atomically edit PPTX text runs, supported speaker note runs, slide order, slide structure, supported object geometry or native object authoring using the current document ID, base revision and expected values."}, func(ctx context.Context, _ *mcp.CallToolRequest, input presentationWrite) (*mcp.CallToolResult, pptx.Snapshot, error) {
		session, release, err := s.acquirePresentation(input.DocumentID)
		if err != nil {
			return nil, pptx.Snapshot{}, err
		}
		defer release()
		result, err := session.Apply(ctx, input.BaseRevision, input.Operations)
		return nil, result, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "restore_pptx_history", Description: "Undo or redo one committed PPTX batch in an open session. Inspect canUndo or canRedo and pass the exact current revision. This saves a new revision. New writes discard redo; closing the session clears history."}, func(ctx context.Context, _ *mcp.CallToolRequest, input presentationHistoryRequest) (*mcp.CallToolResult, pptx.Snapshot, error) {
		session, release, err := s.acquirePresentation(input.DocumentID)
		if err != nil {
			return nil, pptx.Snapshot{}, err
		}
		defer release()
		result, err := session.RestoreHistory(ctx, input.BaseRevision, input.Direction)
		return nil, result, err
	})
}
