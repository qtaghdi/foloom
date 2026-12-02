package docx

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Session owns a single DOCX. mu protects content, revisions and retained events.
// Disk replacement completes before memory and event state advance.
type Session struct {
	mu                 sync.Mutex
	path, id           string
	content            []byte
	pkg                *documentPackage
	revision, sequence uint64
	events             []Event
	history            *historyStore
	pictureAssets      map[string]pictureAsset
	embeddedDownloads  map[string]EmbeddedDownload
	// Injected only by package tests to verify persistence failures before commit.
	rename func(string, string) error
}

// Open validates a bounded local DOCX and starts a new session-scoped revision.
func Open(ctx context.Context, filename string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(filename) || !strings.EqualFold(filepath.Ext(filename), ".docx") {
		return nil, fmt.Errorf("DOCX path must be absolute and end in .docx")
	}
	resolved, err := filepath.EvalSymlinks(filename)
	if err != nil {
		return nil, fmt.Errorf("resolve DOCX path: %w", err)
	}
	content, err := readFile(resolved)
	if err != nil {
		return nil, err
	}
	pkg, err := loadPackage(content)
	if err != nil {
		return nil, err
	}
	s, err := newSession(resolved, content, pkg)
	if err != nil {
		return nil, err
	}
	unlock, err := lockFile(resolved)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = s.checkSource(); err != nil {
		return nil, err
	}
	s.history, err = loadHistory(resolved, content)
	if err != nil {
		return nil, err
	}
	s.revision = s.history.manifest.Revision
	return s, nil
}

func newSession(filename string, content []byte, pkg *documentPackage) (*Session, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	s := &Session{path: filename, id: hex.EncodeToString(id[:]), content: content, pkg: pkg, revision: 1, rename: os.Rename}
	s.history = &historyStore{dir: historyPath(filename), manifest: historyManifest{Version: 1, Revision: 1, Current: historyHash(content)}}
	if _, err := s.snapshotLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func readFile(filename string) ([]byte, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, fmt.Errorf("inspect DOCX file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil, fmt.Errorf("DOCX must be a regular file no larger than 32 MiB")
	}
	// Bound the read even if a non-cooperating writer grows the file after Stat.
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readBounded(file)
}

// Snapshot returns revision-scoped targets. IDs must be refreshed after each commit.
func (s *Session) Snapshot(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// Picture returns only a validated current-revision media asset addressed by a run ID.
func (s *Session) Picture(ctx context.Context, id string) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.HasPrefix(id, s.id+":"+strconv.FormatUint(s.revision, 10)+":") {
		return nil, "", fmt.Errorf("stale DOCX picture")
	}
	asset, ok := s.pictureAssets[id]
	if !ok {
		return nil, "", fmt.Errorf("DOCX picture unavailable")
	}
	return bytes.Clone(asset.data), asset.mime, nil
}

func (s *Session) snapshotLocked() (Snapshot, error) {
	root, err := parseXML(s.pkg.document)
	if err != nil {
		return Snapshot{}, err
	}
	blocks, targetsByID, unsupported, err := s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
	if err != nil {
		return Snapshot{}, err
	}
	s.addPicturePreviews(blocks, targetsByID)
	s.projectEmbeddedObjects(root, blocks, targetsByID)
	s.pkg.projectSmartArt(blocks, targetsByID)
	s.pkg.projectChartTitles(root, blocks, targetsByID)
	numbering := s.pkg.projectNumbering(blocks)
	projectCompoundRestarts(root.child("body"), blocks, targetsByID, numbering, s.pkg.styles)
	bookmarks := s.pkg.projectReferences(root, blocks, targetsByID, numbering)
	warnings := []string{"본문과 단순 표의 지원 텍스트와 일반 문단 구조를 편집합니다. 구역·명시적 페이지 경계·참조는 구조 편집을 보호합니다. 용지, 일부 스타일, 머리글·바닥글과 단순 위아래 그림 배치를 미리 봅니다. 자동 페이지 매김은 지원 범위에서 제외되며 복잡한 떠 있는 그림과 필드의 원본 OOXML은 보존합니다.", "Microsoft Word에서의 재편집과 재저장 호환성은 문서 구조에 따라 달라집니다."}
	if len(s.pkg.styles.byID) > 500 {
		warnings = append(warnings, "스타일 목록은 최대 500개입니다. 나머지 원본 정의는 보존하며 이 UI 목록에서는 생략합니다.")
	}
	if unsupported {
		warnings = append(warnings, "지원하지 않는 구조는 읽기 전용으로 표시하거나 화면에서 생략합니다.")
	}
	if s.history.warning != "" {
		warnings = append(warnings, s.history.warning)
	}
	history := HistoryState{Undo: len(s.history.manifest.Undo), Redo: len(s.history.manifest.Redo)}
	if history.Undo > 0 {
		history.UndoActor = s.history.manifest.Undo[history.Undo-1].Actor
	}
	if history.Redo > 0 {
		history.RedoActor = s.history.manifest.Redo[history.Redo-1].Actor
	}
	sections := []SectionInfo{}
	targets := inspectSections(root, s.id, s.revision)
	headers := s.pkg.headerFooterCatalog(targets)
	_, _, settings, settingsErr := s.pkg.pageSettings(nil)
	s.pkg.protectAmbiguousControlEdits(blocks, targetsByID)
	projectRestrictedControlEdits(root, blocks, targetsByID, settings, settingsErr)
	s.pkg.projectBoundControlEdits(blocks, targetsByID)
	mode := modernControlMode(settings, settingsErr)
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		block.Paragraph.SmartArtInsertable = mode == "15" && s.pkg.protection == "" && targetsByID[block.Paragraph.ID].bodyControlInsertable
		if mode != "15" {
			block.Paragraph.RepeatInsertable = false
			if mode != "14" {
				block.Paragraph.CheckboxInsertable = false
			}
		}
	}
	if s.pkg.protection != "" {
		for _, block := range blocks {
			if block.Paragraph == nil {
				continue
			}
			for _, run := range block.Paragraph.Runs {
				if run.Object == nil {
					continue
				}
				if run.Object.Kind == "math" {
					run.Object.DeleteEditable = false
				}
				if repeat := run.Object.RepeatSection; repeat != nil {
					repeat.Editable, repeat.StructuralEditable = false, false
				}
			}
		}
	}
	projectLineDeletes(blocks, targetsByID, settings, settingsErr)
	projectShapeAnchorOffsets(blocks, targetsByID, s.pkg.document, settings, settingsErr)
	projectTextBoxEdits(blocks, targetsByID, s.pkg.document, settings, settingsErr)
	projectShapeMoves(blocks, targetsByID, settings, settingsErr)
	projectDisplayMathMoves(blocks, targetsByID, settings, settingsErr)
	for _, kind := range []string{"footnote", "endnote"} {
		if root.has(kind + "Reference") {
			s.pkg.projectNotes(kind, root.child("body"), blocks, targetsByID, settings, settingsErr == nil && len(targets) == 1)
		}
	}
	gutterSide := ""
	if settingsErr == nil {
		gutterSide = sectionGutterSide(settings)
	}
	var parity *bool
	var defaultTabStop *int
	if settingsErr == nil {
		value := headerParity(settings)
		parity = &value
		if sectionChildCount(settings, defaultTabStopProperty) == 1 {
			defaultTabStop = previewNumber(attribute(settings.child(defaultTabStopProperty), wordNS, "val"), 1, 32767)
		}
	}
	for index, target := range targets {
		target.info.Gutter = sectionGutter(target.props, gutterSide != "")
		target.info.GutterAtTop = target.info.Gutter != nil && gutterSide == "top"
		target.info.SimplePageFlow = target.info.SimplePageFlow && settingsErr == nil && target.info.Gutter != nil
		target.info.HeaderFooters = headers[index]
		if n := target.props.child("titlePg"); n != nil {
			target.info.FirstPage = onOff(n.attr("val"), true)
		}
		sections = append(sections, target.info)
		for index := target.info.StartBlock; index <= target.info.EndBlock && index < len(blocks); index++ {
			block := &blocks[index]
			if block.Paragraph != nil {
				block.Paragraph.SectionID = target.info.ID
			}
			for row := range block.Rows {
				for cell := range block.Rows[row].Cells {
					for paragraph := range block.Rows[row].Cells[cell].Paragraphs {
						block.Rows[row].Cells[cell].Paragraphs[paragraph].SectionID = target.info.ID
					}
				}
			}
		}
	}
	lists := listCatalog(numbering)
	omitUnsupportedListTabPreview(lists, settings)
	return Snapshot{Protection: s.pkg.protection, Lists: lists, Comments: s.pkg.projectComments(root, blocks), TrackedChanges: root.has("ins") || root.has("del") || root.has("moveFrom") || root.has("moveTo") || root.has("rPrChange") || root.has("pPrChange"), Bookmarks: bookmarks, EvenAndOddHeaders: parity, DefaultTabStop: defaultTabStop, Sections: sections, Styles: s.pkg.styleCatalog(), History: history, ID: s.id, Name: filepath.Base(s.path), Revision: s.revision, Sequence: s.sequence, Blocks: blocks, Page: pageLayout(root.child("body")), Warnings: warnings}, nil
}

type replacement struct {
	start, end int
	data       []byte
}

// Apply validates the entire batch before persisting a candidate. Rejected batches
// never change the current document, revision or event sequence.
func (s *Session) Apply(ctx context.Context, input ApplyInput, actor string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if actor != "ai" && actor != "human" {
		return Snapshot{}, fmt.Errorf("DOCX actor must be human or ai")
	}
	content, err := s.prepareOperations(input, actor)
	if err != nil {
		return Snapshot{}, err
	}
	if content == nil {
		if err := s.checkSource(); err != nil {
			return Snapshot{}, err
		}
		return s.snapshotLocked()
	}
	candidate, err := loadPackage(content)
	if err != nil {
		return Snapshot{}, err
	}
	if _, _, _, err := inspect(candidate.document, s.id, s.revision+1); err != nil {
		return Snapshot{}, err
	}
	m := historyManifest{Version: 1, Revision: s.revision + 1, Current: historyHash(content), Undo: append(append([]historyEntry(nil), s.history.manifest.Undo...), historyEntry{Hash: historyHash(s.content), Size: len(s.content), Actor: actor})}
	trimHistory(&m)
	textOnly := true
	for _, op := range input.Operations {
		if op.Type != "replace_run_text" && op.Type != "replace_cell_text" {
			textOnly = false
			break
		}
	}
	return s.persistHistory(ctx, content, candidate, m, Event{Actor: actor, TextOnly: textOnly})
}

// RecoveryFile validates a draft against the exact in-memory base. It never
// touches the source path, even if another application has replaced the file.
// Draft changes become committed bytes only in an explicitly reopened copy.
func (s *Session) RecoveryFile(ctx context.Context, input ApplyInput) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if input.SessionID != s.id || input.BaseRevision != s.revision {
		return nil, ErrRevisionConflict
	}
	if len(input.Operations) == 0 {
		return append([]byte(nil), s.content...), nil
	}
	content, err := s.prepareOperations(input, "human")
	if err != nil {
		return nil, err
	}
	if content == nil {
		return append([]byte(nil), s.content...), nil
	}
	candidate, err := loadPackage(content)
	if err != nil {
		return nil, err
	}
	if _, _, _, err := inspect(candidate.document, s.id, s.revision+1); err != nil {
		return nil, err
	}
	return content, nil
}

// prepareOperations runs under mu and does not read or write the source.
func (s *Session) prepareOperations(input ApplyInput, actor string) ([]byte, error) {
	if input.SessionID != s.id || input.BaseRevision != s.revision {
		return nil, ErrRevisionConflict
	}
	if len(input.Operations) == 0 || len(input.Operations) > maxOperations {
		return nil, fmt.Errorf("DOCX batch requires 1 to 1000 operations")
	}
	for _, operation := range input.Operations {
		if !s.pkg.protection.allows(operation.Type) {
			return nil, ErrDocumentProtected
		}
	}

	parts, styles, err := s.pkg.prepareStyles(input.Operations)
	if err != nil {
		return nil, err
	}
	root, err := parseXML(s.pkg.document)
	if err != nil {
		return nil, err
	}
	listKeys, numbering, err := s.pkg.prepareNumbering(input.Operations, parts)
	if err != nil {
		return nil, err
	}
	_, targets, _, err := inspect(s.pkg.document, s.id, s.revision)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var edits []replacement
	var usedIDs paragraphIDs
	headerCount := 0
	var drawingID uint64
	nextDrawingID := func() (uint32, error) {
		if drawingID == 0 {
			next, err := s.pkg.availableDrawingID()
			if err != nil {
				return 0, err
			}
			drawingID = uint64(next)
		}
		if drawingID > 1<<32-1 {
			return 0, fmt.Errorf("DOCX drawing IDs exhausted")
		}
		id := uint32(drawingID)
		drawingID++
		return id, nil
	}
	imageCount := 0
	textBytes := 0
	structuralBytes := 0
	var bookmarks *bookmarkIndex
	var layoutTargets map[string]target
	referenceCount := 0
	var revisionIDs map[int64]bool
	var nextRevisionID int64
	var revisionDate string
	var chartCounts map[string]int
	var controlIDs controlIDCounts
	var boundLeaves map[string]boundControlLeaf
	nextControlID := int64(1)
	for _, op := range input.Operations {
		switch op.Type {
		case "update_control_text", "update_control_date", "update_control_choice", "update_control_checkbox", "unwrap_control", "edit_repeat_section":
			if control := targets[op.TargetID].node; control != nil && control.is("sdt") {
				if controlIDs == nil {
					controlIDs, err = s.pkg.contentControlIDs()
					if err != nil {
						return nil, err
					}
				}
				if !controlIDs.allowsEdit(control) {
					return nil, fmt.Errorf("ambiguous DOCX content control identity")
				}
			}
		}
		if op.SmartArtWidthEMU != nil && op.Type != "resize_smartart" {
			return nil, fmt.Errorf("unexpected DOCX SmartArt width")
		}
		if op.TrackedRunFormat != nil && op.Type != "track_run_format" {
			return nil, fmt.Errorf("unexpected DOCX tracked format field")
		}
		if op.Checkbox != nil && op.Type != "insert_control_checkbox" && op.Type != "update_control_checkbox" {
			return nil, fmt.Errorf("unexpected DOCX checkbox input")
		}
		if op.Type == "insert_control_checkbox" || op.Type == "update_control_checkbox" {
			dedicated := Operation{Type: op.Type, TargetID: op.TargetID, Checkbox: op.Checkbox}
			if len(input.Operations) != 1 || !reflect.DeepEqual(op, dedicated) {
				return nil, fmt.Errorf("DOCX checkbox edits require one standalone operation")
			}
			if op.Type == "insert_control_checkbox" {
				edit, err := s.pkg.insertCheckbox(targets[op.TargetID], op.Checkbox, parts)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
			} else {
				up, err := s.pkg.updateCheckbox(targets[op.TargetID], op.Checkbox)
				if err != nil {
					return nil, err
				}
				edits = append(edits, up...)
			}
			continue
		}
		if op.RepeatInsert != nil && op.Type != "insert_repeat_section" {
			return nil, fmt.Errorf("unexpected DOCX repeating section input")
		}
		if op.Type == "insert_repeat_section" {
			dedicated := Operation{Type: op.Type, TargetID: op.TargetID, RepeatInsert: op.RepeatInsert}
			if len(input.Operations) != 1 || !reflect.DeepEqual(op, dedicated) {
				return nil, fmt.Errorf("DOCX repeating section insertion must be a single standalone operation")
			}
			patch, err := s.pkg.insertRepeatSection(targets[op.TargetID], op.RepeatInsert, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, patch)
			continue
		}
		if op.RepeatSection != nil && op.Type != "edit_repeat_section" {
			return nil, fmt.Errorf("unexpected DOCX repeating item operation fields")
		}
		if op.Type == "edit_repeat_section" {
			if len(input.Operations) != 1 || op.SectionID != "" || op.Section != nil || op.Image != nil ||
				op.Reference != nil || op.Comment != nil || op.Math != nil || op.Table != nil {
				return nil, fmt.Errorf("DOCX repeating edit must be a single standalone operation")
			}
			// Inspection and operation parsing use independent XML trees. The
			// range and repeat target must be resolved in the same tree.
			t := targets[op.TargetID]
			if t.kind != "repeat_section" {
				return nil, fmt.Errorf("protected or stale DOCX repeating section")
			}
			patch, err := s.pkg.editRepeatSection(t.node.parent, t, op)
			if err != nil {
				return nil, err
			}
			edits = append(edits, patch...)
			continue
		}
		if op.ControlDateFormat != "" && (op.Type != "insert_control_date" || wordNumericDateLayouts[op.ControlDateFormat] == "") {
			return nil, fmt.Errorf("unsupported DOCX date content control display format")
		}
		if op.ShapeAnchor != nil && op.Type != "update_shape_anchor" {
			return nil, fmt.Errorf("unexpected DOCX shape anchor fields")
		}
		if op.Type == "update_shape_anchor" {
			t := targets[op.TargetID]
			if len(input.Operations) != 1 || t.kind != "shape_anchor" ||
				op.LineSize != nil || op.RectangleSize != nil || op.RectangleColors != nil ||
				op.TextBoxSize != nil || op.EmbeddedBase64 != "" || op.Reference != nil || op.Image != nil ||
				op.Section != nil || op.Paragraphs != nil || op.EndTargetID != "" || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid DOCX shape anchor operation")
			}
			updated, err := s.pkg.updateShapeAnchor(t, op.ShapeAnchor)
			if err != nil {
				return nil, err
			}
			edits = append(edits, updated...)
			continue
		}
		if op.EmbeddedBase64 != "" && op.Type != "update_embedded_package" {
			return nil, fmt.Errorf("unexpected DOCX embedded replacement bytes")
		}
		if op.Type == "update_embedded_package" {
			if len(input.Operations) != 1 || op.TargetID == "" || op.EndTargetID != "" || op.ExpectedText != "" || op.Text != "" ||
				op.Paragraphs != nil || op.Image != nil || op.Reference != nil || op.Comment != nil || op.Math != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.DefaultTabStop != nil || op.ListStart != nil || op.Alignment != "" ||
				op.Bold != nil || op.ChartInsert != nil || op.ChartWidthEMU != nil || op.ChartValue != nil || op.ChoiceOptions != nil ||
				op.TextBoxSize != nil || op.LineSize != nil || op.RectangleSize != nil || op.RectangleColors != nil {
				return nil, fmt.Errorf("DOCX embedded replacement must be a single object operation")
			}
			if err := s.pkg.replaceEmbeddedPackage(root, targets[op.TargetID], op.EmbeddedBase64, parts); err != nil {
				return nil, err
			}
			continue
		}
		if op.ChoiceOptions != nil && op.Type != "insert_control_choice" {
			return nil, fmt.Errorf("unexpected DOCX dropdown options")
		}
		if op.LineSize != nil && op.Type != "insert_line" && op.Type != "resize_line" {
			return nil, fmt.Errorf("unexpected DOCX line size")
		}
		if op.TextBoxSize != nil && op.Type != "resize_textbox" {
			return nil, fmt.Errorf("unexpected DOCX text-box size")
		}
		if op.Type == "resize_textbox" || op.Type == "delete_textbox" {
			if len(input.Operations) != 1 || op.Type == "resize_textbox" && op.TextBoxSize == nil || op.Text != "" || op.ExpectedText != "" ||
				op.EndTargetID != "" || op.Paragraphs != nil || op.Image != nil || op.Reference != nil ||
				op.Comment != nil || op.Math != nil || op.ListDefinition != nil || op.Table != nil ||
				op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.DefaultTabStop != nil || op.ListStart != nil || op.Alignment != "" ||
				op.Bold != nil || op.ChartInsert != nil || op.ChartWidthEMU != nil || op.ChartValue != nil ||
				op.RectangleSize != nil || op.RectangleColors != nil {
				return nil, fmt.Errorf("invalid DOCX text-box operation fields")
			}
			t := targets[op.TargetID]
			if op.Type == "delete_textbox" {
				edit, err := deleteTextBox(t, s.pkg.document)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			updated, err := resizeTextBox(t, s.pkg.document, *op.TextBoxSize)
			if err != nil {
				return nil, err
			}
			edits = append(edits, updated...)
			continue
		}
		if op.DefaultTabStop != nil && op.Type != "update_default_tab_stop" {
			return nil, fmt.Errorf("unexpected DOCX default tab stop")
		}
		if op.Type == "update_default_tab_stop" {
			if len(input.Operations) != 1 || op.DefaultTabStop == nil || *op.DefaultTabStop < 1 || *op.DefaultTabStop > 32767 ||
				op.TargetID != "" || op.EndTargetID != "" || op.ExpectedText != "" || op.Text != "" || op.Paragraphs != nil ||
				op.StyleDefinition != nil || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.Boundary != "" ||
				op.Image != nil || op.Reference != nil || op.Comment != nil || op.Math != nil || op.ListDefinition != nil || op.Table != nil ||
				op.ListStart != nil || op.Alignment != "" || op.Bold != nil || op.ChartInsert != nil || op.ChartWidthEMU != nil ||
				op.ChartValue != nil || op.RectangleSize != nil || op.RectangleColors != nil {
				return nil, fmt.Errorf("DOCX default tab stop requires a single interval between 1 and 32767 twips")
			}
			if err := s.pkg.updateDefaultTabStop(*op.DefaultTabStop, parts); err != nil {
				return nil, err
			}
			continue
		}
		if op.ListStart != nil && op.Type != "restart_compound_sublevel" {
			return nil, fmt.Errorf("unexpected DOCX compound list start")
		}
		if op.Type == "restart_compound_sublevel" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.Paragraphs != nil || op.ExpectedText != "" || op.Text != "" ||
				op.Alignment != "" || op.Bold != nil || op.ChartWidthEMU != nil || op.ChartValue != nil || op.ChartInsert != nil ||
				op.RectangleColors != nil || op.RectangleSize != nil {
				return nil, fmt.Errorf("DOCX compound list restart must be a single operation")
			}
			changes, err := s.pkg.restartCompoundSublevel(root, input, op, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, changes...)
			continue
		}
		if op.Alignment != "" && op.Type != "track_paragraph_alignment" {
			return nil, fmt.Errorf("unexpected DOCX tracked paragraph alignment")
		}
		if op.Bold != nil && op.Type != "track_run_bold" {
			return nil, fmt.Errorf("unexpected DOCX tracked bold field")
		}
		if op.RectangleColors != nil && op.Type != "update_rectangle_colors" {
			return nil, fmt.Errorf("unexpected DOCX rectangle colors")
		}
		if op.RectangleSize != nil && op.Type != "resize_rectangle" {
			return nil, fmt.Errorf("unexpected DOCX rectangle size")
		}
		if op.ChartInsert != nil && op.Type != "insert_chart" {
			return nil, fmt.Errorf("unexpected DOCX chart insertion fields")
		}
		if op.ChartWidthEMU != nil && op.Type != "resize_chart" {
			return nil, fmt.Errorf("unexpected DOCX chart width")
		}
		if op.SmartArtInsert != nil && op.Type != "insert_smartart" {
			return nil, fmt.Errorf("unexpected DOCX SmartArt insertion fields")
		}
		if op.Type == "insert_smartart" {
			dedicated := Operation{Type: op.Type, TargetID: op.TargetID, SmartArtInsert: op.SmartArtInsert}
			t := targets[op.TargetID]
			if op.SmartArtInsert == nil || !reflect.DeepEqual(op, dedicated) || t.kind != "replace_paragraphs" ||
				!t.bodyControlInsertable || s.pkg.protection != "" {
				return nil, fmt.Errorf("DOCX Basic Process requires labels and an editable body paragraph")
			}
			id, err := nextDrawingID()
			if err != nil {
				return nil, err
			}
			edit, err := s.pkg.insertSmartArt(t.paragraph, op.SmartArtInsert.Labels, id, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "resize_smartart" {
			dedicated := Operation{Type: op.Type, TargetID: op.TargetID, SmartArtWidthEMU: op.SmartArtWidthEMU}
			if len(input.Operations) != 1 || op.SmartArtWidthEMU == nil || !reflect.DeepEqual(op, dedicated) {
				return nil, fmt.Errorf("DOCX SmartArt resize requires one operation with a width")
			}
			edit, err := s.pkg.resizeSmartArtPlacement(targets[op.TargetID], *op.SmartArtWidthEMU, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "move_smartart_up" || op.Type == "move_smartart_down" {
			if len(input.Operations) != 1 || !reflect.DeepEqual(op, Operation{Type: op.Type, TargetID: op.TargetID}) {
				return nil, fmt.Errorf("DOCX SmartArt movement requires a standalone operation")
			}
			_, drawingTargets, _, err := inspectDocument(root, s.id, s.revision, s.pkg.styles)
			if err != nil {
				return nil, err
			}
			edit, err := s.pkg.moveSmartArtPlacement(drawingTargets[op.TargetID], op.Type)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "delete_smartart" {
			if len(input.Operations) != 1 || !reflect.DeepEqual(op, Operation{Type: op.Type, TargetID: op.TargetID}) {
				return nil, fmt.Errorf("DOCX SmartArt placement deletion requires a standalone operation")
			}
			edit, err := s.pkg.deleteSmartArtPlacement(targets[op.TargetID])
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.SmartArtStructure != nil && op.Type != "update_smartart_structure" {
			return nil, fmt.Errorf("unexpected DOCX Basic Process structure")
		}
		if op.Type == "update_smartart_structure" {
			dedicated := Operation{Type: op.Type, TargetID: op.TargetID, SmartArtStructure: op.SmartArtStructure}
			if len(input.Operations) != 1 || !reflect.DeepEqual(op, dedicated) {
				return nil, fmt.Errorf("DOCX Basic Process changes require one standalone operation")
			}
			if err := s.pkg.updateSmartArtStructure(targets[op.TargetID], op.SmartArtStructure, parts); err != nil {
				return nil, err
			}
			continue
		}
		if op.SmartArtItem != nil && op.Type != "update_smartart_text" {
			return nil, fmt.Errorf("unexpected DOCX SmartArt item")
		}
		if op.Type == "update_smartart_text" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil ||
				op.Comment != nil || op.Table != nil || op.Section != nil || op.SectionID != "" ||
				op.Paragraphs != nil || op.EndTargetID != "" || op.ChartValue != nil {
				return nil, fmt.Errorf("invalid DOCX SmartArt operation")
			}
			if err := s.pkg.updateSmartArtText(targets[op.TargetID], op, parts); err != nil {
				return nil, err
			}
			continue
		}
		if op.ChartValue != nil && op.Type != "update_chart_value" {
			return nil, fmt.Errorf("unexpected DOCX chart value")
		}
		if op.Type == "update_chart_title" || op.Type == "resize_chart" || op.Type == "update_chart_value" || op.Type == "delete_chart" {
			if layoutTargets == nil {
				_, layoutTargets, _, err = s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
				if err != nil {
					return nil, err
				}
			}
			t := layoutTargets[op.TargetID]
			if t.kind != "chart" || seen[op.TargetID] ||
				op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil {
				return nil, fmt.Errorf("invalid DOCX chart operation")
			}
			seen[op.TargetID] = true
			if op.Type == "delete_chart" {
				if op.Text != "" || op.ExpectedText != "" {
					return nil, fmt.Errorf("invalid DOCX chart deletion fields")
				}
				edit, err := s.pkg.deleteInlineChart(t)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			if chartCounts == nil {
				chartCounts = s.pkg.chartUseCounts(root)
			}
			switch op.Type {
			case "resize_chart":
				if op.ChartWidthEMU == nil || op.Text != "" || op.ExpectedText != "" {
					return nil, fmt.Errorf("invalid DOCX chart resize fields")
				}
				edit, err := s.pkg.resizeInlineChart(t, chartCounts, *op.ChartWidthEMU)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
			case "update_chart_value":
				if op.ChartValue == nil || op.Text != "" || op.ExpectedText != "" {
					return nil, fmt.Errorf("invalid DOCX chart value fields")
				}
				if err := s.pkg.updateChartValue(t, chartCounts, *op.ChartValue, parts); err != nil {
					return nil, err
				}
			default:
				if err := s.pkg.updateChartTitle(t, chartCounts, op, parts); err != nil {
					return nil, err
				}
			}
			continue
		}
		if op.Type == "resize_line" || op.Type == "delete_line" {
			t := targets[op.TargetID]
			if t.kind != "inline_line" || seen[op.TargetID] || op.Type == "resize_line" && op.LineSize == nil ||
				op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid DOCX line operation")
			}
			seen[op.TargetID] = true
			if op.Type == "delete_line" {
				_, _, settings, settingsErr := s.pkg.pageSettings(nil)
				ranges, valid := contentControlRanges(t.paragraph.parent)
				if !allowControlEditsInSettings(settings, settingsErr) || !valid || ranges[t.paragraph] || !simpleLineDeletion(t.run) {
					return nil, fmt.Errorf("invalid or protected DOCX line deletion")
				}
				edits = append(edits, replacement{start: t.run.start, end: t.run.end})
				continue
			}
			updated, err := resizeInlineLine(s.pkg.document, t, *op.LineSize)
			if err != nil {
				return nil, err
			}
			edits = append(edits, updated...)
			continue
		}
		if op.Type == "update_rectangle_colors" || op.Type == "delete_rectangle" || op.Type == "resize_rectangle" {
			t := targets[op.TargetID]
			if t.kind != "inline_rectangle" || seen[op.TargetID] ||
				op.Type == "update_rectangle_colors" && op.RectangleColors == nil ||
				op.Type == "resize_rectangle" && op.RectangleSize == nil ||
				op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid DOCX rectangle operation")
			}
			seen[op.TargetID] = true
			if op.Type == "delete_rectangle" {
				edits = append(edits, replacement{start: t.run.start, end: t.run.end})
				continue
			}
			var updated []replacement
			var err error
			if op.Type == "resize_rectangle" {
				updated, err = resizeInlineRectangle(s.pkg.document, t, *op.RectangleSize)
			} else {
				updated, err = editInlineRectangleColors(s.pkg.document, t, *op.RectangleColors)
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, updated...)
			continue
		}
		if op.Type == "split_note_paragraph" || op.Type == "split_section_paragraph" || op.Type == "split_layout_paragraph" || op.Type == "merge_section_paragraph" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil {
				return nil, fmt.Errorf("invalid DOCX paragraph split fields")
			}
			var edit replacement
			var err error
			switch op.Type {
			case "split_note_paragraph":
				_, noteTargets, _, inspectErr := s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
				if inspectErr != nil {
					return nil, inspectErr
				}
				edit, err = splitNoteParagraph(s.pkg.document, noteTargets[op.TargetID], op, usedParagraphIDs(root))
			case "split_section_paragraph", "split_layout_paragraph", "merge_section_paragraph":
				_, styledTargets, _, inspectErr := inspectDocument(root, s.id, s.revision, s.pkg.styles)
				if inspectErr != nil {
					return nil, inspectErr
				}
				if op.Type == "split_section_paragraph" {
					edit, err = splitSectionEndingParagraph(s.pkg.document, styledTargets[op.TargetID], op, usedParagraphIDs(root))
				} else if op.Type == "merge_section_paragraph" {
					edit, err = mergeSectionParagraph(s.pkg.document, styledTargets[op.TargetID], op)
				} else {
					edit, err = splitLayoutParagraph(s.pkg.document, styledTargets[op.TargetID], op, usedParagraphIDs(root))
				}
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "update_control_date" || op.Type == "update_control_choice" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil {
				return nil, fmt.Errorf("DOCX date control editing requires a single operation")
			}
			var updates []replacement
			var err error
			if op.Type == "update_control_choice" {
				updates, err = s.pkg.updateControlChoice(targets[op.TargetID], op.ExpectedText, op.Text)
			} else {
				updates, err = s.pkg.updateControlDate(targets[op.TargetID], op.ExpectedText, op.Text)
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, updates...)
			continue
		}
		if op.Type == "unwrap_control" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" ||
				op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("DOCX content control removal requires one operation with the control run ID")
			}
			edit, err := s.pkg.unwrapControl(targets[op.TargetID])
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		shapeMove := op.Type == "move_shape_up" || op.Type == "move_shape_down"
		if shapeMove || op.Type == "move_chart_up" || op.Type == "move_chart_down" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" ||
				op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("DOCX drawing movement requires one operation with the drawing run ID")
			}
			_, drawingTargets, _, err := inspectDocument(root, s.id, s.revision, s.pkg.styles)
			if err != nil {
				return nil, err
			}
			t := drawingTargets[op.TargetID]
			var edit replacement
			if shapeMove {
				_, _, settings, settingsErr := s.pkg.pageSettings(nil)
				if !inlineShapeTarget(t) || !allowControlEditsInSettings(settings, settingsErr) {
					return nil, fmt.Errorf("protected or unsupported DOCX shape movement")
				}
				edit, err = movePreservedParagraph(s.pkg.document, t, op.Type)
			} else {
				edit, err = s.pkg.moveInlineChart(t, op.Type)
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "move_bookmark_up" || op.Type == "move_bookmark_down" || op.Type == "move_hyperlink_up" || op.Type == "move_hyperlink_down" ||
			op.Type == "move_note_up" || op.Type == "move_note_down" || op.Type == "move_comment_up" || op.Type == "move_comment_down" {
			if op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid DOCX paragraph move fields")
			}
			if layoutTargets == nil {
				_, layoutTargets, _, err = s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
				if err != nil {
					return nil, err
				}
			}
			edit, err := movePreservedParagraph(s.pkg.document, layoutTargets[op.TargetID], op.Type)
			if err != nil {
				return nil, err
			}
			structuralBytes += len(edit.data)
			if structuralBytes > maxPartBytes {
				return nil, fmt.Errorf("DOCX batch replacement XML exceeds 16 MiB limit")
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "track_run_text" || op.Type == "track_run_bold" || op.Type == "track_run_format" || op.Type == "track_paragraph_alignment" || op.Type == "track_paragraph_break" || op.Type == "track_paragraph_merge" {
			if op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX tracked change fields")
			}
			if revisionIDs == nil {
				revisionIDs = s.pkg.revisionIDs(root)
				revisionDate = time.Now().UTC().Format(time.RFC3339)
			}
			author := "사용자"
			if actor == "ai" {
				author = "AI"
			}
			var edit replacement
			var err error
			switch op.Type {
			case "track_paragraph_break", "track_paragraph_merge":
				if len(input.Operations) != 1 {
					return nil, fmt.Errorf("DOCX tracked paragraph boundary change must stand alone")
				}
				_, styledTargets, _, inspectErr := inspectDocument(root, s.id, s.revision, s.pkg.styles)
				if inspectErr != nil {
					return nil, inspectErr
				}
				if op.Type == "track_paragraph_break" {
					edit, err = trackParagraphBreak(s.pkg.document, styledTargets[op.TargetID], op, usedParagraphIDs(root), author, revisionDate, revisionIDs, &nextRevisionID)
				} else {
					edit, err = trackParagraphMerge(s.pkg.document, styledTargets[op.TargetID], op, author, revisionDate, revisionIDs, &nextRevisionID)
				}
			case "track_paragraph_alignment":
				edit, err = trackedParagraphAlignment(s.pkg.document, targets[op.TargetID], op, author, revisionDate, revisionIDs, &nextRevisionID)
			case "track_run_bold", "track_run_format":
				edit, err = trackedRunFormatEdit(s.pkg.document, targets[op.TargetID], op, author, revisionDate, revisionIDs, &nextRevisionID)
			default:
				edit, err = trackedTextEdit(s.pkg.document, targets[op.TargetID], op, author, revisionDate, revisionIDs, &nextRevisionID)
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			referenceCount++
			continue
		}
		if op.Type == "reply_comment" {
			if op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment == nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" ||
				referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX comment reply fields")
			}
			if err := s.pkg.appendCommentReply(root, op.TargetID, *op.Comment, actor, parts); err != nil {
				return nil, err
			}
			referenceCount++
			continue
		}
		if op.Type == "resolve_comment" || op.Type == "reopen_comment" {
			key := "comment:" + op.TargetID
			if op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" ||
				seen[key] || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX comment state fields")
			}
			if err := s.pkg.setCommentDone(op.TargetID, op.Type == "resolve_comment", parts); err != nil {
				return nil, err
			}
			seen[key] = true
			referenceCount++
			continue
		}
		if op.Type == "accept_revision" || op.Type == "reject_revision" {
			if op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX revision review fields")
			}
			if t := targets[op.TargetID]; t.kind == "tracked_paragraph_break" {
				if len(input.Operations) != 1 {
					return nil, fmt.Errorf("DOCX paragraph break review must stand alone")
				}
				// Inherited page breaks are part of the real review boundary.
				_, styledTargets, _, err := inspectDocument(root, s.id, s.revision, s.pkg.styles)
				if err != nil {
					return nil, err
				}
				edit, err := paragraphBreakRevisionReplacement(s.pkg.document, styledTargets[op.TargetID], op.Type)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			if t := targets[op.TargetID]; t.kind == "tracked_alignment" {
				changes, err := alignmentRevisionReplacement(s.pkg.document, t, op.Type)
				if err != nil {
					return nil, err
				}
				edits = append(edits, changes...)
				referenceCount++
				continue
			}
			edit, err := revisionReplacement(s.pkg.document, targets[op.TargetID], op.Type)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			referenceCount++
			continue
		}
		if op.Type == "update_table" {
			key := "table:" + op.TargetID
			t, ok := targets[op.TargetID]
			if !ok || seen[key] || op.Table == nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid or duplicate DOCX table operation")
			}
			if (op.Table.Action == "insert_body_paragraph_before" || op.Table.Action == "insert_caption") && (op.Image != nil || op.Reference != nil ||
				op.Comment != nil || op.Math != nil || op.ListDefinition != nil || op.Boundary != "" ||
				op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil) {
				return nil, fmt.Errorf("unexpected DOCX table insertion operation fields")
			}
			seen[key] = true
			if op.Table.Action == "insert_caption" {
				if len(input.Operations) != 1 {
					return nil, fmt.Errorf("DOCX numbered table caption must be added as a single operation")
				}
				changes, err := s.pkg.insertTableCaption(t, *op.Table)
				if err != nil {
					return nil, err
				}
				edits = append(edits, changes...)
				continue
			}
			edit, err := tableReplacement(s.pkg.document, t, *op.Table)
			if err != nil {
				return nil, err
			}
			structuralBytes += len(edit.data)
			if structuralBytes > maxPartBytes {
				return nil, fmt.Errorf("DOCX batch replacement XML exceeds 16 MiB limit")
			}
			edits = append(edits, edit)
			continue
		}
		if op.Table != nil {
			return nil, fmt.Errorf("unexpected DOCX table fields")
		}
		if op.Type == "update_math" {
			if op.Math != nil && (op.Math.Action == "move_display_up" || op.Math.Action == "move_display_down") {
				dedicated := Operation{Type: op.Type, TargetID: op.TargetID, Math: &MathEdit{Action: op.Math.Action}}
				if len(input.Operations) != 1 || !reflect.DeepEqual(op, dedicated) {
					return nil, fmt.Errorf("DOCX display equation movement requires one standalone operation")
				}
				_, _, settings, settingsErr := s.pkg.pageSettings(nil)
				if !allowDisplayMathMoves(settings, settingsErr) {
					return nil, fmt.Errorf("protected DOCX display equation movement")
				}
				_, styledTargets, _, err := inspectDocument(root, s.id, s.revision, s.pkg.styles)
				if err != nil {
					return nil, err
				}
				edit, err := movePreservedParagraph(s.pkg.document, styledTargets[op.TargetID], op.Math.Action)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			t, ok := targets[op.TargetID]
			if !ok || op.Math == nil || op.Comment != nil || op.Reference != nil || op.Image != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX equation operation")
			}
			edit, err := mathReplacement(s.pkg.document, t, *op.Math)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			referenceCount++
			continue
		}
		if op.Math != nil {
			return nil, fmt.Errorf("unexpected DOCX equation fields")
		}
		if op.Type == "add_comment" {
			t, ok := targets[op.TargetID]
			key := "comment:" + op.TargetID
			if !ok || seen[key] || op.Comment == nil || op.Reference != nil || op.Image != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid or duplicate DOCX comment operation")
			}
			if end := targets[op.Comment.EndRunID]; len(input.Operations) != 1 && end.paragraph != nil && end.paragraph != t.paragraph {
				return nil, fmt.Errorf("DOCX comments across paragraphs require a single operation")
			}
			seen[key] = true
			changes, err := s.pkg.appendComment(root, t, *op.Comment, actor, targets, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, changes...)
			referenceCount++
			continue
		}
		if op.Comment != nil {
			return nil, fmt.Errorf("unexpected DOCX comment fields")
		}
		if op.Type == "update_reference" {
			t, ok := targets[op.TargetID]
			if !ok && op.Reference != nil && op.Reference.Action == "update_toc" {
				_, styledTargets, _, inspectErr := inspectDocument(root, s.id, s.revision, s.pkg.styles)
				if inspectErr != nil {
					return nil, inspectErr
				}
				t, ok = styledTargets[op.TargetID]
			}
			if !ok || op.Reference == nil || op.Image != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" || referenceCount >= 32 {
				return nil, fmt.Errorf("invalid DOCX reference operation")
			}
			if op.Reference.Action != "insert_figure_ref" && op.Reference.FigureID != "" {
				return nil, fmt.Errorf("unexpected DOCX figure reference target")
			}
			if op.Reference.Action == "insert_figure_ref" && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX figure reference must stand alone")
			}
			if op.Reference.Action != "insert_table_ref" && op.Reference.TableID != "" {
				return nil, fmt.Errorf("unexpected DOCX table reference target")
			}
			if op.Reference.Action == "insert_table_ref" && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX table reference must stand alone")
			}
			if (op.Reference.Action == "rename_bookmark" || op.Reference.Action == "delete_bookmark") && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX bookmark edit must stand alone")
			}
			if (op.Reference.Action == "insert_bookmark_number_ref" || op.Reference.Action == "refresh_bookmark_ref") && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX bookmark field edit must stand alone")
			}
			switch op.Reference.Action {
			case "insert_toc", "update_toc", "insert_figure_list", "insert_table_list", "update_caption_list":
				if len(input.Operations) != 1 {
					return nil, fmt.Errorf("DOCX table of contents or caption list edit must stand alone")
				}
			}
			if bookmarks == nil {
				index := readBookmarks(root)
				bookmarks = &index
			}
			var replacements []replacement
			switch op.Reference.Action {
			case "insert_figure_ref":
				replacements, err = s.pkg.insertFigureReference(t, targets[op.Reference.FigureID], *op.Reference, bookmarks)
			case "insert_table_ref":
				replacements, err = s.pkg.insertTableReference(t, targets[op.Reference.TableID], *op.Reference, bookmarks)
			default:
				replacements, err = s.pkg.referenceEdits(s.pkg.document, t, *op.Reference, bookmarks, parts)
			}
			if err != nil {
				return nil, err
			}
			edits = append(edits, replacements...)
			referenceCount++
			continue
		}
		if op.Reference != nil {
			return nil, fmt.Errorf("unexpected DOCX reference fields")
		}
		if op.Type == "move_picture_caption_up" || op.Type == "move_picture_caption_down" ||
			op.Type == "move_picture_caption_previous_cell" || op.Type == "move_picture_caption_next_cell" {
			if len(input.Operations) != 1 || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil ||
				op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("DOCX picture caption movement must stand alone")
			}
			if layoutTargets == nil {
				_, layoutTargets, _, err = s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
				if err != nil {
					return nil, err
				}
			}
			edit, err := s.pkg.movePictureCaption(layoutTargets[op.TargetID], op.Type)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Type == "insert_picture_caption" || op.Type == "edit_picture_caption" {
			if seen[op.Type] || op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil ||
				op.ListDefinition != nil || op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" ||
				op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Type == "insert_picture_caption" && op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid or duplicate DOCX figure caption operation")
			}
			seen[op.Type] = true
			t := targets[op.TargetID]
			if t.pictureCellCaption && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX table cell picture caption must stand alone")
			}
			if op.Type == "edit_picture_caption" {
				edit, err := s.pkg.editPictureCaption(t, op.ExpectedText, op.Text)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			added, err := s.pkg.pictureCaption(t, op.Text)
			if err != nil {
				return nil, err
			}
			edits = append(edits, added...)
			continue
		}
		if op.Type == "insert_textbox" || op.Type == "insert_rectangle" || op.Type == "insert_line" || op.Type == "insert_control_text" || op.Type == "insert_control_date" || op.Type == "insert_control_choice" || op.Type == "insert_chart" {
			t := targets[op.TargetID]
			if t.kind != "replace_paragraphs" || t.paragraph == nil || !t.paragraph.parent.is("body") ||
				op.Image != nil || op.Reference != nil || op.Math != nil || op.Comment != nil || op.ListDefinition != nil ||
				op.Table != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil ||
				op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.ExpectedText != "" {
				return nil, fmt.Errorf("DOCX inline object requires an editable body paragraph")
			}
			if op.Type == "insert_rectangle" && op.Text != "" {
				return nil, fmt.Errorf("unexpected DOCX rectangle text")
			}
			if op.Type == "insert_textbox" && (len(op.Text) > 1024 || !validText(op.Text) || strings.TrimSpace(op.Text) == "") {
				return nil, fmt.Errorf("DOCX text box requires plain text")
			}
			if op.Type == "insert_control_text" || op.Type == "insert_control_date" || op.Type == "insert_control_choice" {
				if len(op.Text) > 1024 || !validText(op.Text) || strings.TrimSpace(op.Text) == "" {
					return nil, fmt.Errorf("DOCX content control requires non-empty plain text of up to 1024 bytes")
				}
				if controlIDs == nil {
					controlIDs, err = s.pkg.contentControlIDs()
					if err != nil {
						return nil, err
					}
				}
				for controlIDs[nextControlID] != 0 {
					nextControlID++
				}
				control := inlinePlainControl(nextControlID, op.Text)
				if op.Type == "insert_control_date" {
					_, _, settings, settingsErr := s.pkg.pageSettings(nil)
					ranges, valid := contentControlRanges(t.paragraph.parent)
					if !validControlDate(op.Text) || !allowControlEditsInSettings(settings, settingsErr) || !valid || ranges[t.paragraph] {
						return nil, fmt.Errorf("invalid or protected DOCX date content control")
					}
					format := op.ControlDateFormat
					if format == "" {
						format = controlDateFormat
					}
					control = inlineDateControl(nextControlID, op.Text, format)
				}
				if op.Type == "insert_control_choice" {
					_, _, settings, settingsErr := s.pkg.pageSettings(nil)
					ranges, valid := contentControlRanges(t.paragraph.parent)
					if !allowControlEditsInSettings(settings, settingsErr) || !valid || ranges[t.paragraph] {
						return nil, fmt.Errorf("protected DOCX dropdown content control")
					}
					control, err = inlineChoiceControl(nextControlID, op.Text, op.ChoiceOptions)
					if err != nil {
						return nil, err
					}
				}
				edits = append(edits, appendParagraphContent(s.pkg.document, t.paragraph, control))
				nextControlID++
				continue
			}
			id, err := nextDrawingID()
			if err != nil {
				return nil, err
			}
			if op.Type == "insert_chart" {
				if op.ChartInsert == nil || op.Text != "" {
					return nil, fmt.Errorf("DOCX chart creation requires chartInsert")
				}
				edit, err := s.pkg.insertChart(t.paragraph, *op.ChartInsert, id, parts)
				if err != nil {
					return nil, err
				}
				edits = append(edits, edit)
				continue
			}
			var drawing string
			switch op.Type {
			case "insert_line":
				if op.LineSize == nil || !op.LineSize.valid() || op.Text != "" {
					return nil, fmt.Errorf("DOCX line creation requires width and height from 1 to 1440 pt")
				}
				drawing = inlineLine(id, *op.LineSize)
			case "insert_rectangle":
				drawing = inlineRectangle(id)
			default:
				drawing = inlineTextBox(id, op.Text)
			}
			edits = append(edits, appendParagraphContent(s.pkg.document, t.paragraph, drawing))
			continue
		}
		if op.Type == "update_image" {
			target, ok := targets[op.TargetID]
			if !ok || op.Image == nil || op.ListDefinition != nil || op.Table != nil || op.Math != nil || op.Comment != nil || op.Reference != nil || op.Boundary != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.StyleDefinition != nil || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" {
				return nil, fmt.Errorf("invalid DOCX image operation")
			}
			if imageCount >= 4 {
				return nil, fmt.Errorf("DOCX batch image limit exceeded")
			}
			if op.Image.Action == "set_placement" &&
				(strings.HasPrefix(op.Image.Placement, "square_") || op.Image.Placement == "floating_offset") && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX square or offset picture placement must stand alone")
			}
			if op.Image.Action == "align" || op.Image.Action == "set_placement" {
				if layoutTargets == nil {
					_, layoutTargets, _, err = s.pkg.inspectWithPreservedParagraphMoves(root, s.id, s.revision)
					if err != nil {
						return nil, err
					}
				}
				target = layoutTargets[op.TargetID]
			}
			if op.Image.Action == "set_placement" && op.Image.Placement == inlinePlacement &&
				(target.importedPictureOffset != nil || target.importedPictureAlign != nil) && len(input.Operations) != 1 {
				return nil, fmt.Errorf("DOCX imported picture inline conversion must stand alone")
			}
			var edit replacement
			if op.Image.Action == "set_alt" || op.Image.Action == "delete" || op.Image.Action == "resize" || op.Image.Action == "replace" || op.Image.Action == "crop" || op.Image.Action == "rotate" || op.Image.Action == "align" || op.Image.Action == "set_placement" {
				edit, err = s.pkg.pictureUpdateReplacement(target, *op.Image, parts)
			} else {
				id, allocationErr := nextDrawingID()
				if allocationErr != nil {
					return nil, allocationErr
				}
				edit, err = s.pkg.imageInsertion(s.pkg.document, target, *op.Image, id, parts)
			}
			if err != nil {
				return nil, err
			}
			imageCount++
			edits = append(edits, edit)
			continue
		}
		if op.Image != nil {
			return nil, fmt.Errorf("unexpected DOCX image fields")
		}
		if op.Type == "update_boundary" {
			key := "boundary:" + op.TargetID
			target, ok := targets[op.TargetID]
			removeTrailing := op.Boundary == "no_page_after" || op.Boundary == "no_column_after"
			supported := target.kind == "replace_paragraphs" ||
				target.kind == "update_boundary" && (op.Boundary == "page_before" || op.Boundary == "no_page_before" || removeTrailing || op.Boundary == "remove_section") ||
				target.kind == "update_trailing_boundary" && removeTrailing ||
				target.kind == "update_section_boundary" && (op.Boundary == "remove_section" || removeTrailing || op.Boundary == "move_section_earlier" || op.Boundary == "move_section_later")
			if seen[key] || !ok || !supported || op.ExpectedText != "" || op.EndTargetID != "" || op.Section != nil || op.SectionID != "" || op.EvenAndOddHeaders != nil || op.Paragraphs != nil || op.Text != "" || op.StyleDefinition != nil {
				return nil, fmt.Errorf("invalid or stale DOCX boundary target")
			}
			seen[key] = true
			replacements, err := boundaryReplacements(target.paragraph.parent.parent, s.pkg.document, s.id, s.revision, target.paragraph, op.Boundary)
			if err != nil {
				return nil, err
			}
			edits = append(edits, replacements...)
			continue
		}
		if op.Boundary != "" {
			return nil, fmt.Errorf("unexpected DOCX boundary field")
		}
		if op.Type == "update_header_parity" {
			if seen[op.Type] || op.EvenAndOddHeaders == nil || op.Section != nil || op.SectionID != "" || op.TargetID != "" || op.EndTargetID != "" || op.Paragraphs != nil || op.Text != "" || op.ExpectedText != "" || op.StyleDefinition != nil {
				return nil, fmt.Errorf("invalid or duplicate DOCX header parity operation")
			}
			seen[op.Type] = true
			if err := s.pkg.updateHeaderParity(*op.EvenAndOddHeaders, parts); err != nil {
				return nil, err
			}
			continue
		}
		if op.EvenAndOddHeaders != nil {
			return nil, fmt.Errorf("unexpected DOCX header parity field")
		}
		if op.Type == "update_section" {
			key := "section:" + op.SectionID
			if seen[key] {
				return nil, fmt.Errorf("duplicate DOCX section update")
			}
			seen[key] = true
			if op.Section == nil {
				return nil, fmt.Errorf("DOCX section update requires settings")
			}
			headerCount += len(op.Section.HeaderFooters)
			if headerCount > 32 {
				return nil, fmt.Errorf("DOCX batch permits 32 header/footer updates")
			}
			edit, err := s.pkg.sectionReplacement(s.pkg.document, root, s.id, s.revision, op, parts)
			if err != nil {
				return nil, err
			}
			edits = append(edits, edit)
			continue
		}
		if op.Section != nil || op.SectionID != "" {
			return nil, fmt.Errorf("unexpected DOCX section fields")
		}
		if op.Type == "define_style" || op.Type == "define_list" {
			continue
		}
		for _, p := range op.Paragraphs {
			if p.Format != nil {
				if err := validateStyleReference(styles, p.Format.StyleID, "paragraph"); err != nil {
					return nil, err
				}
			}
			for _, r := range p.Runs {
				if r.Style != nil {
					if err := validateStyleReference(styles, r.Style.StyleID, "character"); err != nil {
						return nil, err
					}
				}
			}
		}
		t, ok := targets[op.TargetID]
		if op.Type == "replace_paragraphs" {
			last, exists := targets[op.EndTargetID]
			if !ok || !exists || t.kind != "replace_paragraphs" || last.kind != "replace_paragraphs" || seen[op.TargetID] {
				return nil, fmt.Errorf("unsupported, duplicate or stale DOCX paragraph target")
			}
			for _, edit := range edits {
				if t.node.start < edit.end && edit.start < last.node.end || edit.start == edit.end && edit.start >= t.node.start && edit.start < last.node.end {
					return nil, fmt.Errorf("overlapping DOCX operations must be combined into one paragraph plan")
				}
			}
			seen[op.TargetID] = true
			op, err := resolveParagraphLists(op, listKeys, numbering)
			if err != nil {
				return nil, err
			}
			if usedIDs == nil {
				usedIDs = usedParagraphIDs(root)
			}
			edit, err := paragraphReplacement(s.pkg.document, targets, op, styles, usedIDs)
			if err != nil {
				return nil, err
			}
			for _, paragraph := range op.Paragraphs {
				for _, run := range paragraph.Runs {
					textBytes += len(run.Text)
				}
			}
			if textBytes > 4<<20 {
				return nil, fmt.Errorf("DOCX batch text exceeds 4 MiB")
			}
			structuralBytes += len(edit.data)
			if structuralBytes > maxPartBytes {
				return nil, fmt.Errorf("DOCX batch replacement XML exceeds 16 MiB limit")
			}
			edits = append(edits, edit)
			continue
		}
		if op.EndTargetID != "" || op.Paragraphs != nil {
			return nil, fmt.Errorf("unexpected paragraph fields on text operation")
		}
		bound := op.Type == "update_control_text" && t.kind == "bound_control_text"
		if !ok || t.kind != op.Type && !bound || t.kind == "embedded_preview" || seen[op.TargetID] {
			return nil, fmt.Errorf("unsupported, duplicate or stale DOCX target")
		}
		seen[op.TargetID] = true
		editingObjectText := op.Type == "update_control_text" || op.Type == "update_textbox_text"
		if editingObjectText && (len(op.Text) > 1024 || !validText(op.Text) || op.SectionID != "") {
			return nil, fmt.Errorf("DOCX object requires plain text of up to 1024 bytes")
		}
		if op.ExpectedText != t.text {
			return nil, fmt.Errorf("DOCX expected text mismatch")
		}
		textBytes += len(op.Text)
		if textBytes > 4<<20 {
			return nil, fmt.Errorf("DOCX batch text exceeds 4 MiB")
		}
		if !validInlineText(op.Text) {
			return nil, fmt.Errorf("DOCX text exceeds 64 KiB or contains unsupported control characters")
		}
		if bound {
			if boundLeaves == nil {
				boundLeaves = s.pkg.boundControlLeaves(targets)
			}
			leaf, available := boundLeaves[op.TargetID]
			if !available {
				return nil, fmt.Errorf("protected or unsupported DOCX bound content control")
			}
			if op.Text != t.text {
				updated, err := leaf.update(op.Text)
				if err != nil {
					return nil, err
				}
				parts[leaf.part] = updated
			}
		}
		if op.Text == t.text {
			continue
		}
		n := t.node
		for _, edit := range edits {
			if n.start < edit.end && edit.start < n.end {
				return nil, fmt.Errorf("overlapping DOCX operations must be combined into one paragraph plan")
			}
		}
		if editingObjectText {
			for _, story := range t.textStories {
				changes, err := plainRunTextEdits(s.pkg.document, story, t.text, op.Text)
				if err != nil {
					return nil, err
				}
				edits = append(edits, changes...)
			}
			continue
		}
		opening := string(s.pkg.document[n.start:n.inner])
		if n.is("p") || n.is("r") {
			// Insert into a verified empty container. A local namespace declaration
			// makes this independent of the imported document's chosen prefix.
			content := inlineXML(op.Text)
			if n.is("r") {
				opening, closing := scopedOpening(n, s.pkg.document, false)
				var props string
				if p := n.child("rPr"); p != nil {
					props = string(s.pkg.document[p.start:p.end])
				}
				edits = append(edits, replacement{n.start, n.end, []byte(opening + props + content + closing)})
				continue
			}
			if n.is("p") {
				content = `<w:r xmlns:w="` + wordNS + `">` + content + `</w:r>`
			}
			if strings.HasSuffix(opening, "/>") {
				name := strings.TrimSuffix(strings.Fields(strings.TrimPrefix(opening, "<"))[0], "/>")
				edits = append(edits, replacement{n.start, n.end, []byte(strings.TrimSuffix(opening, "/>") + ">" + content + "</" + name + ">")})
			} else {
				edits = append(edits, replacement{n.endStart, n.endStart, []byte(content)})
			}
			continue
		}
		if strings.ContainsAny(op.Text, "\n\t") {
			if !plainTextAttributes(n) {
				return nil, fmt.Errorf("DOCX inline break cannot replace opaque text attributes")
			}
			edits = append(edits, replacement{n.start, n.end, []byte(inlineXML(op.Text))})
			continue
		}
		edit, err := replaceTextNode(s.pkg.document, n, op.Text)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit)
	}
	if len(edits) == 0 && len(parts) == 0 {
		return nil, nil
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	for i := 1; i < len(edits); i++ {
		if edits[i].start < edits[i-1].end || edits[i].start == edits[i-1].start {
			return nil, fmt.Errorf("overlapping DOCX operations must be combined into one paragraph plan")
		}
	}
	size := len(s.pkg.document)
	for _, e := range edits {
		size += len(e.data) - (e.end - e.start)
	}
	if size > maxPartBytes {
		return nil, fmt.Errorf("DOCX document XML exceeds 16 MiB limit")
	}
	document := make([]byte, 0, size)
	offset := 0
	for _, e := range edits {
		document = append(document, s.pkg.document[offset:e.start]...)
		document = append(document, e.data...)
		offset = e.end
	}
	document = append(document, s.pkg.document[offset:]...)
	return s.pkg.serializeParts(document, parts)
}

func replaceTextNode(data []byte, n *node, text string) (replacement, error) {
	opening := string(data[n.start:n.inner])
	// Self-closing text elements need an explicit close tag after insertion.
	if strings.HasSuffix(opening, "/>") {
		name := strings.Fields(strings.TrimPrefix(opening, "<"))[0]
		name = strings.TrimSuffix(strings.TrimSuffix(name, "/>"), ">")
		space := false
		for _, a := range n.attrs {
			if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" {
				space = true
				if a.Value != "preserve" && strings.TrimSpace(text) != text {
					return replacement{}, fmt.Errorf("target whitespace mode cannot preserve edge spaces")
				}
			}
		}
		opening = strings.TrimSuffix(opening, "/>")
		if !space {
			opening += ` xml:space="preserve"`
		}
		opening += ">"
		return replacement{n.start, n.end, []byte(opening + escapeText(text) + "</" + name + ">")}, nil
	} else {
		// Preserve existing whitespace semantics without rewriting surrounding
		// run attributes or namespace declarations.
		space := false
		for _, a := range n.attrs {
			if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" {
				space = true
			}
		}
		if space {
			// Existing default whitespace semantics cannot preserve new edge spaces.
			for _, a := range n.attrs {
				if a.Name.Local == "space" && a.Value != "preserve" && strings.TrimSpace(text) != text {
					return replacement{}, fmt.Errorf("target whitespace mode cannot preserve edge spaces")
				}
			}
		} else {
			opening = strings.TrimSuffix(opening, ">") + ` xml:space="preserve">`
		}
		return replacement{n.start, n.endStart, []byte(opening + escapeText(text))}, nil
	}
}

func (s *Session) checkSource() error {
	content, err := readFile(s.path)
	if err != nil || sha256.Sum256(content) != sha256.Sum256(s.content) {
		return ErrExternalChange
	}
	return nil
}

// EventsAfter returns a bounded replay. A gap or future cursor explicitly asks
// the browser to reload, so a disconnected client never silently loses changes.
func (s *Session) EventsAfter(ctx context.Context, after uint64) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if after > s.sequence || len(s.events) > 0 && after < s.events[0].Sequence-1 {
		return []Event{{Sequence: s.sequence, Revision: s.revision, Type: "docx.reload"}}, nil
	}
	out := []Event{}
	for _, e := range s.events {
		if e.Sequence > after {
			out = append(out, e)
		}
	}
	return out, nil
}

// ID is immutable for the lifetime of a session.
func (s *Session) ID() string { return s.id }

// SourcePath identifies the normalized file owned by this session. It is immutable.
func (s *Session) SourcePath() string { return s.path }
