package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qtaghdi/foloom/internal/formats/docx"
)

type docxOpenInput struct {
	Path string `json:"path" jsonschema:"Absolute local .docx path"`
}
type docxCreateInput struct {
	Path   string              `json:"path" jsonschema:"New absolute .docx destination. Existing files are never overwritten."`
	Blocks []docx.InitialBlock `json:"blocks" jsonschema:"Ordered paragraph and rectangular table blocks"`
}
type docxOpenResponse struct {
	Document   docx.Snapshot `json:"document"`
	BrowserURL string        `json:"browserUrl,omitempty"`
}

// DOCX has its own concrete session until two adapters demonstrate a useful
// shared contract. XLSX routes and active workbook semantics remain unchanged.
func (s *Server) OpenDOCX(ctx context.Context, path string) (docx.Snapshot, error) {
	s.openMu.Lock()
	defer s.openMu.Unlock()
	if s.scoped {
		return docx.Snapshot{}, fmt.Errorf("open files through the workspace endpoint")
	}
	if retained := s.findDocument(path); retained != nil && retained.Kind == "docx" {
		s.sessionMu.Lock()
		s.docxSession = retained.server.docxSession
		s.sessionMu.Unlock()
		return retained.server.docxSnapshot(ctx)
	}
	if err := s.checkDocumentLimit(); err != nil {
		return docx.Snapshot{}, err
	}
	next, err := docx.Open(ctx, path)
	if err != nil {
		return docx.Snapshot{}, err
	}
	if _, err := s.registerDocument(next.SourcePath(), nil, next); err != nil {
		return docx.Snapshot{}, err
	}
	s.sessionMu.Lock()
	s.docxSession = next
	s.sessionMu.Unlock()
	return next.Snapshot(ctx)
}
func (s *Server) createDOCX(ctx context.Context, input docxCreateInput) (docx.Snapshot, error) {
	s.openMu.Lock()
	defer s.openMu.Unlock()
	if s.scoped {
		return docx.Snapshot{}, fmt.Errorf("create files through the workspace endpoint")
	}
	if err := s.checkDocumentLimit(); err != nil {
		return docx.Snapshot{}, err
	}
	next, err := docx.Create(ctx, input.Path, input.Blocks)
	if err != nil {
		return docx.Snapshot{}, err
	}
	if _, err := s.registerDocument(next.SourcePath(), nil, next); err != nil {
		return docx.Snapshot{}, err
	}
	s.sessionMu.Lock()
	s.docxSession = next
	s.sessionMu.Unlock()
	return next.Snapshot(ctx)
}
func (s *Server) acquireDOCX() (*docx.Session, func(), error) {
	s.sessionMu.RLock()
	if s.docxSession == nil {
		s.sessionMu.RUnlock()
		return nil, func() {}, fmt.Errorf("DOCX is not open; call open_docx or create_docx first")
	}
	return s.docxSession, s.sessionMu.RUnlock, nil
}
func (s *Server) docxSnapshot(ctx context.Context) (docx.Snapshot, error) {
	session, release, err := s.acquireDOCX()
	if err != nil {
		return docx.Snapshot{}, err
	}
	defer release()
	return session.Snapshot(ctx)
}
func (s *Server) applyDOCX(ctx context.Context, input docx.ApplyInput, actor string) (docx.Snapshot, error) {
	if !s.scoped && input.SessionID != "" {
		s.sessionMu.RLock()
		document := s.documents[input.SessionID]
		s.sessionMu.RUnlock()
		if document != nil && document.Kind == "docx" {
			return document.server.applyDOCX(ctx, input, actor)
		}
	}
	session, release, err := s.acquireDOCX()
	if err != nil {
		return docx.Snapshot{}, err
	}
	defer release()
	return session.Apply(ctx, input, actor)
}
func (s *Server) restoreDOCX(ctx context.Context, input docx.HistoryInput, actor string) (docx.Snapshot, error) {
	if !s.scoped && input.SessionID != "" {
		s.sessionMu.RLock()
		document := s.documents[input.SessionID]
		s.sessionMu.RUnlock()
		if document != nil && document.Kind == "docx" {
			return document.server.restoreDOCX(ctx, input, actor)
		}
	}
	session, release, err := s.acquireDOCX()
	if err != nil {
		return docx.Snapshot{}, err
	}
	defer release()
	return session.RestoreHistory(ctx, input, actor)
}
func (s *Server) docxLaunchURL(id string) (string, error) {
	url, err := s.issueBrowserLaunchURL()
	if url != "" {
		url += "?format=docx"
		url += "&document=" + id
	}
	return url, err
}
func (s *Server) addDOCXTools(server *mcp.Server) {
	closedWorld, destructive, nonDestructive := false, true, false
	mcp.AddTool(server, &mcp.Tool{Name: "open_docx", Title: "DOCX 열기", Description: "Open an absolute local DOCX path. Open browserUrl for direct editing. Read the document protection mode and warnings before using editable run IDs.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, input docxOpenInput) (*mcp.CallToolResult, docxOpenResponse, error) {
		snapshot, err := s.OpenDOCX(ctx, input.Path)
		if err != nil {
			return nil, docxOpenResponse{}, err
		}
		url, err := s.docxLaunchURL(snapshot.ID)
		return nil, docxOpenResponse{Document: snapshot, BrowserURL: url}, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "create_docx", Title: "DOCX 생성", Description: "Create a new local DOCX with paragraph and simple rectangular table blocks. Never overwrites an existing destination. Open browserUrl for editing.", Annotations: &mcp.ToolAnnotations{DestructiveHint: &nonDestructive, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, input docxCreateInput) (*mcp.CallToolResult, docxOpenResponse, error) {
		snapshot, err := s.createDOCX(ctx, input)
		if err != nil {
			return nil, docxOpenResponse{}, err
		}
		url, err := s.docxLaunchURL(snapshot.ID)
		return nil, docxOpenResponse{Document: snapshot, BrowserURL: url}, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "compare_docx", Title: "DOCX 판본 비교", Description: "Build a separate review copy from two open DOCX sessions at their current committed revisions. Supported body text is recorded as native tracked changes. The response reports ambiguous or unsupported body block ranges and neither source is modified.", Annotations: &mcp.ToolAnnotations{DestructiveHint: &nonDestructive, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, input compareDOCXInput) (*mcp.CallToolResult, compareDOCXResponse, error) {
		reply, _, err := s.compareDOCX(ctx, input)
		if err != nil {
			return nil, reply, err
		}
		reply.BrowserURL, err = s.docxLaunchURL(reply.Document.ID)
		return nil, reply, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "get_docx", Title: "DOCX 확인", Description: "Inspect the active DOCX revision, session ID, ordered body paragraphs, tables, document protection, editable run IDs, tracked revision previews including revisionReadOnlyReason, and compatibility warnings.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, docx.Snapshot, error) {
		snapshot, err := s.docxSnapshot(ctx)
		return nil, snapshot, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "apply_docx_operations", Title: "DOCX 편집", Description: "Atomically edit a DOCX using the operation schema and the current sessionId, baseRevision, and applicable IDs from get_docx. " +
		"Use replace_run_text or replace_cell_text with exact expectedText for text. LF inserts an inline break. " +
		"Use replace_paragraphs for a contiguous editable sibling range with source IDs and exact paragraph texts joined by LF. Set a planned run's useParagraphDefaults to true to use its destination paragraph style instead of copying run properties from its valid source ID. " +
		"Use merge_section_paragraph alone with the first target run advertising mergeSectionParagraph and its expectedText. An empty run is valid if the paragraph contains only the section properties. " +
		"Paragraph plans support styles, direction, spacing, tab stops, and list references. Define styles with define_style. In a paragraph style definition, paragraph.tabs updates only the positions supplied; align clear suppresses a tab stop at that position. Set nextStyleId to a paragraph style in the same document or an empty string to clear it. " +
		"Use clearParagraph in a paragraph style definition to resume inheritance of align, bidi, textDirection, left, right, firstLine, before, after, or line by removing only those explicit overrides. Do not set and clear the same property in one request. " +
		"Use define_list to create a nine-level list with kind bullet, decimal, upperRoman, lowerRoman, upperLetter, or lowerLetter. Set compound to true on a fresh numbered list to include upper-level counters. Restart a supported list level with sourceId, level, and start. Use restart_compound_sublevel with targetId, endTargetId, and listStart for contiguous terminal compound children marked compoundRestart. " +
		"Use list {key, level} to apply a new definition in the same batch, {id, level} to continue a list from snapshot.lists, or {id:0, level:0} to remove numbering. " +
		"Use update_section for paper settings and supported header or footer text, PAGE, and NUMPAGES fields, including compactPageNumbers to combine the two fields, or update_boundary for supported page and section breaks, including section_next_column, section_even_page, and section_odd_page. " +
		"Use update_table, update_image, and update_math for supported tables, inline pictures, and equations. insert_control_date accepts optional controlDateFormat with an ISO value; update_control_date retains the original display format. Send one update_embedded_package operation with a current replaceable icon ID and same-format embeddedBase64 up to 512 KiB. Use update_table with table {action: insert_caption, caption} and a table ID with tableCaptionInsertable to add one numbered caption. " +
		"Use move_picture_caption_up or move_picture_caption_down alone with a current inline picture run ID advertising moveCaptionUp or moveCaptionDown. A supported complete Writer SEQ field and its bookmark move with the picture within the body or the same simple table cell. Use move_picture_caption_previous_cell or move_picture_caption_next_cell alone with an inline picture advertising moveCaptionPreviousCell or moveCaptionNextCell to move its caption and bookmark to the adjacent empty cell in the same fixed-width row. " +
		"Use update_image with image {action: set_placement, placement: floating_offset, horizontalOffsetEmu, verticalOffsetEmu} for a picture advertising offset limits. For importedAnchor, omitting verticalOffsetEmu preserves the current vertical position. A Writer picture marked restoreInline can be converted to an inline picture with one update_image using image {action: set_placement, placement: inline}. " +
		"To move a dedicated display equation, send one update_math with its run ID and math {action: move_display_up} or {action: move_display_down}. Check object.moveDisplayMathUp or object.moveDisplayMathDown first. The display wrapper, justification and paragraph properties move together. " +
		"Use update_math with math {action: insert_matrix, matrix: [[a, b], [c, d]]} and an editable paragraph ID, or math {action: edit_matrix_cell, matrixCell: {row, column, expectedText, text}} and a supported matrix run ID. Rectangular matrices support two through four rows and columns. Use insert_nested with nested {kind, numerator, denominator}; kinds are root_fraction, fraction_root_numerator, fraction_root_denominator. Use edit_nested_leaf with nestedLeaf {leaf, expectedText, text} and a supported nested math run ID. Matrix coordinates start at 1. Use edit_matrix_axis with matrixAxis {axis, mode, index, values}; values are new cells for insertion or exact expected cells for deletion. " +
		"Use update_reference for supported links, bookmarks, footnotes, endnotes, and date fields. With an editable body paragraph ID, use {action: insert_table_ref, tableId} for a table with tableCaptionReference; the native REF displays and links to the caption number. " +
		"Use insert_line with an editable body paragraph ID and lineSize {widthEmu, heightEmu} to append an inline diagonal line. Use resize_line with a supported line run ID and lineSize to update both dimensions. Use delete_line with a supported line run ID marked deleteEditable. Use update_shape_anchor alone with a supported imported shape run marked importedShape.anchor.offset and shapeAnchor {horizontalEmu, verticalEmu}, using the advertised limits. Use insert_rectangle for a basic inline shape, update_rectangle_colors to set its fill and outline, resize_rectangle to set both dimensions, and delete_rectangle to remove a supported rectangle. Use move_shape_up or move_shape_down alone with a supported line, rectangle or text-box run ID marked moveShapeUp or moveShapeDown to move its dedicated body paragraph across an eligible adjacent paragraph. Use insert_textbox for an inline text box. Use resize_textbox alone with a supported run marked textBoxSize and textBoxSize {widthEmu, heightEmu} to change its paired inline extents, including matched Writer DrawingML and VML dimensions. Use delete_textbox alone with a supported text-box run ID marked deleteEditable to remove the box while keeping its paragraph. Use insert_control_text to append a plain text control to an editable body paragraph. Use insert_control_date with an editable body paragraph ID and text for a valid YYYY-MM-DD date. Use update_control_date alone with a run ID marked dateControl, expectedText for the current date, and text for the new YYYY-MM-DD date. Use insert_control_choice with an editable paragraph ID, choiceOptions [{label, value}], and text for the initial display label. Use update_control_choice alone with a run ID marked choiceControl, expectedText for its current display value and text for a different listed option. A controlLock of sdtLocked permits advertised value edits but prevents removing the control. contentLocked and sdtContentLocked prevent value edits. Use unwrap_control alone with a control run ID marked unwrapEditable to remove a plain text control while keeping its runs. Use update_control_text or update_textbox_text to edit supported object text, and update_chart_title or resize_chart for supported local charts. Use insert_chart with an editable body paragraph ID and chartInsert {kind, title, points: [{label, value}]} for a self-contained pie, bar, or line chart. Omit kind for a pie chart. Use update_chart_value with chartValue {series, point, expectedValue, value} for a chart exposing chartSeries, with zero-based series and point indices. For legacy chartValues, omit series. Use delete_chart with a chart run ID to remove one supported inline placement while retaining its package parts. Supported fixed-width table cells expose the same actions and publish a cell width limit in chartFrame.maxWidthEmu. Use move_chart_up or move_chart_down alone with a chart run ID and the corresponding moveChartUp or moveChartDown capability to move a dedicated chart paragraph across an eligible neighboring paragraph. " +
		"Use insert_repeat_section alone with a body paragraph ID marked repeatSectionInsertable and repeatSectionInsert {title, items}. It inserts a new Word repeating section immediately after that paragraph. " +
		"Use insert_control_checkbox alone with checkbox {checked, label} and a body paragraph ID marked checkboxInsertable. For update_control_checkbox send the current run ID and checkbox {expected, checked}, reading the boolean object.checkbox first. " +
		"Use edit_repeat_section alone with an editable repeatSection run ID, the current item in expectedText, and repeatSection {action, index}. Use the one-based index and action update_text, duplicate, or delete. Send the new text for update_text. Duplicating or deleting requires structuralEditable. " +
		"Use update_smartart_structure alone with a Basic Process run advertising smartArt.processEdit. Send smartArtStructure {action, expectedLast, label}; append requires label and delete_last removes the last step. When processEdit.moveStep is present, use action move_step with one-based adjacent step and destination, expectedLast, expectedStep, and expectedDestination. This keeps the original stage and presentation identities. " +
		"Use update_smartart_text alone for a supported Basic Process run. Select a one-based smartArtItem from smartArt.editableItems and send expectedText and the new text. " +
		"Use add_comment to annotate text, or resolve_comment and reopen_comment with an eligible imported comment ID. Use move_comment_up or move_comment_down with a body paragraph ID advertising moveCommentUp or moveCommentDown to move its wholly contained comment ranges to the adjacent position. " +
		"Use track_run_text to record a simple text replacement or deletion. Use track_run_format with a run marked boldTrackable, exact expectedText, and trackedRunFormat {italic, underline, strike} with at least one boolean. Use track_paragraph_alignment with a body paragraph ID and alignment (start, center, end, justify). Use track_paragraph_break with the active body run, exact current text, and text before the split. Use track_paragraph_merge with the first paragraph ID to record deletion of the boundary to the next paragraph. Use accept_revision or reject_revision on supported tracked changes. " +
		"Respect the protection mode from get_docx. A comments-only document accepts comment operations. A tracked-only document accepts explicit tracked edits. Keep edits within the editable targets returned by get_docx. Do not overlap operations. Refresh the document after a conflict.", Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, input docx.ApplyInput) (*mcp.CallToolResult, docx.Snapshot, error) {
		snapshot, err := s.applyDOCX(ctx, input, "ai")
		return nil, snapshot, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "restore_docx_history", Title: "DOCX 실행 취소·다시 실행", Description: "Restore one complete accepted DOCX batch from the shared chronological human/AI history. Inspect history, sessionId and current revision first. direction is undo or redo. New writes discard redo. Refresh after conflicts.", Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &closedWorld}}, func(ctx context.Context, _ *mcp.CallToolRequest, input docx.HistoryInput) (*mcp.CallToolResult, docx.Snapshot, error) {
		snapshot, err := s.restoreDOCX(ctx, input, "ai")
		return nil, snapshot, err
	})
}
func (s *Server) docxRoutes() {
	s.mux.Handle("POST /api/docx/export", s.requireSession(http.HandlerFunc(s.exportDOCXDraft)))
	s.mux.HandleFunc("GET /docx", s.docxIndex)
	s.mux.Handle("GET /api/docx", s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		snapshot, err := s.docxSnapshot(r.Context())
		if err != nil {
			writeError(w, http.StatusConflict, err)
			return
		}
		writeJSON(w, http.StatusOK, snapshot)
	})))
	s.mux.Handle("GET /api/docx/picture", s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, release, err := s.acquireDOCX()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer release()
		raw, mime, err := session.Picture(r.Context(), r.URL.Query().Get("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write(raw)
	})))
	s.mux.Handle("GET /api/docx/embedded", s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, release, err := s.acquireDOCX()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer release()
		file, err := session.EmbeddedDocument(r.Context(), r.URL.Query().Get("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", file.MIME)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(file.Data)
		}
	})))
	s.mux.Handle("POST /api/docx/operations", s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var input docx.ApplyInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid DOCX request: %w", err))
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeError(w, http.StatusBadRequest, fmt.Errorf("DOCX request must contain one JSON value"))
			return
		}
		snapshot, err := s.applyDOCX(r.Context(), input, "human")
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, docx.ErrRevisionConflict) || errors.Is(err, docx.ErrExternalChange) || errors.Is(err, docx.ErrWriterBusy) {
				status = http.StatusConflict
			} else if errors.Is(err, docx.ErrDocumentProtected) {
				status = http.StatusForbidden
			}
			writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusOK, snapshot)
	})))
	s.mux.Handle("POST /api/docx/history", s.requireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var input docx.HistoryInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid DOCX history request: %w", err))
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeError(w, http.StatusBadRequest, fmt.Errorf("DOCX history request must contain one JSON value"))
			return
		}
		snapshot, err := s.restoreDOCX(r.Context(), input, "human")
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, docx.ErrRevisionConflict) || errors.Is(err, docx.ErrExternalChange) || errors.Is(err, docx.ErrWriterBusy) {
				status = http.StatusConflict
			} else if errors.Is(err, docx.ErrDocumentProtected) {
				status = http.StatusForbidden
			}
			writeError(w, status, err)
			return
		}
		writeJSON(w, http.StatusOK, snapshot)
	})))
	s.mux.Handle("GET /api/docx/events", s.requireSession(http.HandlerFunc(s.docxEvents)))
}
func (s *Server) docxIndex(w http.ResponseWriter, r *http.Request) {
	if token := r.URL.Query().Get("token"); token != "" {
		if !tokenMatches(token, s.browserToken) {
			http.Error(w, "invalid session token", http.StatusUnauthorized)
			return
		}
		s.setBrowserSessionCookie(w, r)
		http.Redirect(w, r, "/docx", http.StatusSeeOther)
		return
	}
	if !s.validSessionCookie(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := staticFS.ReadFile("static/docx.html")
	if err != nil {
		http.Error(w, "DOCX UI unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(body)
}
func (s *Server) docxEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	after := uint64(0)
	value := r.Header.Get("Last-Event-ID")
	if value == "" {
		value = r.URL.Query().Get("after")
	}
	if value != "" {
		var err error
		after, err = strconv.ParseUint(value, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	_, release, err := s.acquireDOCX()
	if err == nil {
		release()
	}
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, ": connected\n\n")
	flusher.Flush()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		session, release, err := s.acquireDOCX()
		if err != nil {
			return
		}
		if session.ID() != r.URL.Query().Get("session") {
			events, _ := session.EventsAfter(r.Context(), ^uint64(0))
			release()
			for _, event := range events {
				data, _ := json.Marshal(event)
				_, _ = fmt.Fprintf(w, "event: docx\ndata: %s\n\n", data)
			}
			flusher.Flush()
			return
		}
		events, err := session.EventsAfter(r.Context(), after)
		release()
		if err != nil {
			return
		}
		for _, event := range events {
			data, _ := json.Marshal(event)
			_, _ = fmt.Fprintf(w, "id: %d\nevent: docx\ndata: %s\n\n", event.Sequence, data)
			after = event.Sequence
		}
		_, _ = io.WriteString(w, ": keepalive\n\n")
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}
