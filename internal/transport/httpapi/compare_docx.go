package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/qtaghdi/foloom/internal/formats/docx"
)

type compareDOCXInput struct {
	Original savedFileInput `json:"original" jsonschema:"Committed original DOCX session and revision"`
	Revised  savedFileInput `json:"revised" jsonschema:"Committed revised DOCX session and revision"`
	Name     string         `json:"name" jsonschema:"New name for the downloadable review copy"`
}

type compareDOCXResponse struct {
	Document   *openedDocument    `json:"document"`
	Report     docx.CompareReport `json:"report"`
	BrowserURL string             `json:"browserUrl,omitempty"`
}

func (s *Server) compareDOCX(ctx context.Context, input compareDOCXInput) (compareDOCXResponse, int, error) {
	var reply compareDOCXResponse
	if s.scoped {
		return reply, http.StatusNotFound, fmt.Errorf("문서 비교는 작업 공간에서 사용하세요")
	}
	if input.Original.SessionID == "" || input.Revised.SessionID == "" || input.Original.SessionID == input.Revised.SessionID ||
		input.Original.BaseRevision == 0 || input.Revised.BaseRevision == 0 {
		return reply, http.StatusBadRequest, fmt.Errorf("서로 다른 DOCX와 각각의 저장된 리비전을 지정하세요")
	}
	name, err := docxName(input.Name)
	if err != nil {
		return reply, http.StatusBadRequest, err
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	if err = s.checkDocumentLimit(); err == nil {
		err = s.checkDocumentName(name)
	}
	if err != nil {
		return reply, http.StatusConflict, err
	}

	s.sessionMu.RLock()
	original := s.documents[input.Original.SessionID]
	revised := s.documents[input.Revised.SessionID]
	s.sessionMu.RUnlock()
	if original == nil || original.Kind != "docx" || revised == nil || revised.Kind != "docx" {
		return reply, http.StatusNotFound, fmt.Errorf("비교할 두 DOCX 문서를 먼저 여세요")
	}
	_, before, _, err := original.server.savedFile(ctx, input.Original)
	if err != nil {
		return reply, http.StatusConflict, err
	}
	_, after, _, err := revised.server.savedFile(ctx, input.Revised)
	if err != nil {
		return reply, http.StatusConflict, err
	}
	content, report, err := docx.Compare(ctx, before, after)
	if err != nil {
		return reply, http.StatusUnprocessableEntity, err
	}
	document, err := s.openDOCXCopy(ctx, name, "copy", content)
	if err != nil {
		return reply, http.StatusInternalServerError, fmt.Errorf("검토 사본을 만들지 못했습니다")
	}
	return compareDOCXResponse{Document: document, Report: report}, http.StatusCreated, nil
}

func (s *Server) handleCompareDOCX(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var input compareDOCXInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, fmt.Errorf("DOCX 판본 비교 요청이 올바르지 않습니다"))
		return
	}
	reply, status, err := s.compareDOCX(r.Context(), input)
	if err != nil {
		writeError(w, status, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, reply)
}
