package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

func (s *Server) printXLSX(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		writeError(w, http.StatusForbidden, errors.New("XLSX printing is available on the local computer only"))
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
	if kind != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		writeError(w, http.StatusBadRequest, errors.New("select an XLSX workbook"))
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
	result, err := xlsx.RenderPrintPDF(r.Context(), content)
	switch {
	case errors.Is(err, xlsx.ErrPrintUnsupported):
		writeError(w, http.StatusUnprocessableEntity, err)
	case errors.Is(err, xlsx.ErrPrintUnavailable), errors.Is(err, xlsx.ErrPrintBusy):
		writeError(w, http.StatusServiceUnavailable, err)
	case err != nil:
		writeError(w, http.StatusBadGateway, fmt.Errorf("XLSX PDF conversion did not finish"))
	default:
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Length", strconv.Itoa(len(result)))
		_, _ = w.Write(result)
	}
}
