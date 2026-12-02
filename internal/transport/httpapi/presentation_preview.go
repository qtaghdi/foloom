package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/qtaghdi/foloom/internal/formats/pptx"
)

func (s *Server) presentationPicture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	revision, revisionErr := strconv.Atoi(query.Get("revision"))
	slide, slideErr := strconv.Atoi(query.Get("slide"))
	object, objectErr := strconv.ParseUint(query.Get("object"), 10, 32)
	if revisionErr != nil || slideErr != nil || objectErr != nil || revision < 1 || slide < 1 || object < 1 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("프레젠테이션 그림 요청을 확인하세요"))
		return
	}
	session, release, err := s.acquirePresentation(query.Get("document"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	defer release()
	raw, contentType, err := session.PicturePreview(r.Context(), revision, slide, uint32(object))
	if err != nil {
		if errors.Is(err, pptx.ErrConflict) {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeError(w, http.StatusNotFound, fmt.Errorf("표시할 수 있는 PPTX 그림을 찾을 수 없습니다"))
		return
	}
	w.Header().Set("Content-Type", contentType)
	_, _ = w.Write(raw)
}
