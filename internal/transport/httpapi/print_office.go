package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/qtaghdi/foloom/internal/formats/docx"
	"github.com/qtaghdi/foloom/internal/formats/pptx"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
	"github.com/qtaghdi/foloom/internal/localoffice"
)

func (s *Server) printOfficePDF(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		writeError(w, http.StatusForbidden, errors.New("Office PDF export is available on the local computer only"))
		return
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	var input savedFileInput
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF ||
		input.BaseRevision == 0 || input.SessionID == "" || input.SessionID != r.URL.Query().Get("document") {
		writeError(w, http.StatusBadRequest, errors.New("provide the document session and committed revision"))
		return
	}
	receipt, content, kind, err := s.savedFile(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	wantKind := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	render := xlsx.RenderPrintPDF
	switch r.URL.Path {
	case "/api/pptx/print-pdf":
		wantKind = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		render = pptx.RenderPrintPDF
	case "/api/docx/print-pdf":
		wantKind = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		render = docx.RenderPrintPDF
	}
	if kind != wantKind {
		writeError(w, http.StatusBadRequest, errors.New("select a document of the requested format"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Document-ID", receipt.ID)
	w.Header().Set("X-Document-Revision", strconv.FormatUint(receipt.Revision, 10))
	if r.URL.Path == "/api/xlsx/print-plan" {
		plan, err := xlsx.InspectPrintPlan(content)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, xlsx.ErrPrintUnsupported)
			return
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	result, err := render(r.Context(), content)
	switch {
	case errors.Is(err, xlsx.ErrPrintUnsupported), errors.Is(err, localoffice.ErrUnsafe):
		writeError(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, localoffice.ErrUnavailable), errors.Is(err, localoffice.ErrBusy):
		writeError(w, http.StatusServiceUnavailable, err)
	case err != nil:
		writeError(w, http.StatusBadGateway, errors.New("PDF conversion did not finish"))
	default:
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Length", strconv.Itoa(len(result)))
		_, _ = w.Write(result)
	}
}
