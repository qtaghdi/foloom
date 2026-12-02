package pptx

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:embed starter.pptx
var starter []byte

var ErrConflict = errors.New("프레젠테이션이 변경되었습니다. 다시 연 다음 변경 사항을 확인하세요")

type Snapshot struct {
	ID                string             `json:"id"`
	Name              string             `json:"name"`
	Revision          int                `json:"revision"`
	Slides            []Slide            `json:"slides"`
	ReadOnly          bool               `json:"readOnly"`
	SlideSize         *SlideSize         `json:"slideSize,omitempty"`
	Layouts           []SlideLayout      `json:"layouts,omitempty"`
	MasterBackgrounds []MasterBackground `json:"masterBackgrounds,omitempty"`
	MasterTitleFonts  []MasterTitleFont  `json:"masterTitleFonts,omitempty"`
	MasterTexts       []MasterText       `json:"masterTexts,omitempty"`
	ThemeAccents      []ThemeAccent      `json:"themeAccents,omitempty"`
	CanUndo           bool               `json:"canUndo"`
	CanRedo           bool               `json:"canRedo"`
}

type SlideSize struct {
	WidthEMU  int32 `json:"widthEmu"`
	HeightEMU int32 `json:"heightEmu"`
}
type Operation struct {
	Slide        int                 `json:"slide,omitempty"`
	Run          int                 `json:"run,omitempty"`
	ExpectedText string              `json:"expectedText,omitempty"`
	Text         string              `json:"text,omitempty"`
	Object       *ObjectEdit         `json:"object,omitempty"`
	Order        []int               `json:"order,omitempty"`
	Structure    *SlideStructureEdit `json:"structure,omitempty"`
	Authoring    *SlideObjectEdit    `json:"authoring,omitempty"`
	Note         *SpeakerNotesEdit   `json:"note,omitempty"`
}

type ObjectEdit struct {
	ID       uint32   `json:"id"`
	Expected Geometry `json:"expected"`
	Geometry Geometry `json:"geometry"`
}

type Session struct {
	mu           sync.Mutex
	id, filename string
	revision     int
	data         []byte
	checksum     [32]byte
	slides       []slidePart
	signed       bool
	size         SlideSize
	layouts      []registeredLayout
	closed       bool
	history      presentationHistory
}

func Open(ctx context.Context, filename string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(filename) || !strings.EqualFold(filepath.Ext(filename), ".pptx") {
		return nil, fmt.Errorf("PPTX 파일의 절대 경로를 입력하세요")
	}
	real, err := filepath.EvalSymlinks(filename)
	if err != nil {
		return nil, err
	}
	data, err := readFile(real)
	if err != nil {
		return nil, err
	}
	_, slides, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	return &Session{id: hex.EncodeToString(id[:]), filename: real, revision: 1,
		data: data, checksum: sha256.Sum256(data), slides: slides, signed: metadata.signed, size: metadata.size, layouts: metadata.layouts}, nil
}

func Create(ctx context.Context, filename string) (*Session, error) {
	if !filepath.IsAbs(filename) || !strings.EqualFold(filepath.Ext(filename), ".pptx") {
		return nil, fmt.Errorf("새 PPTX 파일의 절대 경로를 입력하세요")
	}
	_, slides, metadata, err := readPackage(starter)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(filename))
	if err != nil {
		return nil, err
	}
	filename = filepath.Join(dir, filepath.Base(filename))
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	err = publish(ctx, filename, starter, func(candidate string) error { return os.Link(candidate, filename) })
	if err != nil {
		return nil, err
	}
	return &Session{id: hex.EncodeToString(id[:]), filename: filename, revision: 1, data: starter,
		checksum: sha256.Sum256(starter), slides: slides, signed: metadata.signed, size: metadata.size, layouts: metadata.layouts}, nil
}

func (s *Session) Path() string { return s.filename }
func (s *Session) ID() string   { return s.id }
func (s *Session) Snapshot() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Snapshot{}, os.ErrClosed
	}
	return s.snapshot(), nil
}

func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.data = nil
	s.slides = nil
	s.layouts = nil
	s.history = presentationHistory{}
}

func (s *Session) snapshot() Snapshot {
	slides := make([]Slide, len(s.slides))
	for i, slide := range s.slides {
		runs := make([]string, len(slide.runs))
		for j, run := range slide.runs {
			runs[j] = run.text
		}

		slides[i] = Slide{Number: i + 1, Runs: runs, Objects: snapshotObjects(slide.objects), GroupedObjects: snapshotObjects(slide.groupedObjects), Layout: slide.layoutID, CanChangeLayout: slide.canChangeLayout, CompatibleLayouts: slices.Clone(slide.compatibleLayouts), Background: slide.background}
		if len(slide.notes.runs) > 0 {
			notes := &SpeakerNotes{Runs: make([]string, len(slide.notes.runs)), Editable: slide.notes.editable && !s.signed}
			for j, run := range slide.notes.runs {
				notes.Runs[j] = run.text
			}
			slides[i].Notes = notes
		}
	}
	snapshot := Snapshot{ID: s.id, Name: filepath.Base(s.filename), Revision: s.revision, Slides: slides, ReadOnly: s.signed,
		CanUndo: s.history.canUndo(), CanRedo: s.history.canRedo()}
	lastMaster, lastTitleMaster, lastTextMaster, lastTheme := 0, 0, 0, 0
	for _, layout := range s.layouts {
		snapshot.Layouts = append(snapshot.Layouts, layout.SlideLayout)
		if !s.signed && layout.Master != lastMaster && layout.masterColor != "" {
			snapshot.MasterBackgrounds = append(snapshot.MasterBackgrounds, MasterBackground{Master: layout.Master, Color: layout.masterColor})
			lastMaster = layout.Master
		}
		if !s.signed && layout.Master != lastTitleMaster && layout.masterTitleFamily != "" {
			snapshot.MasterTitleFonts = append(snapshot.MasterTitleFonts, MasterTitleFont{Master: layout.Master, Family: layout.masterTitleFamily})
			lastTitleMaster = layout.Master
		}
		if !s.signed && layout.Master != lastTextMaster {
			for _, record := range layout.masterTexts {
				snapshot.MasterTexts = append(snapshot.MasterTexts, record.value)
			}
			lastTextMaster = layout.Master
		}
		if !s.signed && layout.Master != lastTheme && len(layout.themeAccents) > 0 {
			for _, slot := range themeAccentSlots {
				if value := layout.themeAccents[slot]; value.color != "" {
					snapshot.ThemeAccents = append(snapshot.ThemeAccents, ThemeAccent{Theme: layout.Master, Slot: slot, Color: value.color})
				}
			}
			lastTheme = layout.Master
		}
	}
	if s.size.WidthEMU > 0 {
		size := s.size
		snapshot.SlideSize = &size
	}
	return snapshot
}

func snapshotObjects(parts []objectPart) []Object {
	objects := make([]Object, len(parts))
	for index, part := range parts {
		objects[index] = part.Object
		if part.Preview != nil {
			preview := *part.Preview
			preview.TextRuns = slices.Clone(part.Preview.TextRuns)
			objects[index].Preview = &preview
		}
		if info := part.Authoring; info != nil {
			clone := *info
			if info.Style != nil {
				style := *info.Style
				clone.Style = &style
			}
			objects[index].Authoring = &clone
		}
	}
	return objects
}

func (s *Session) Download(ctx context.Context, revision int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.closed {
		return nil, os.ErrClosed
	}
	if revision != s.revision {
		return nil, ErrConflict
	}
	if err := s.checkSource(); err != nil {
		return nil, err
	}
	return bytes.Clone(s.data), nil
}

func (s *Session) Apply(ctx context.Context, revision int, operations []Operation) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Snapshot{}, os.ErrClosed
	}
	if revision != s.revision {
		return Snapshot{}, ErrConflict
	}
	if s.signed {
		return Snapshot{}, fmt.Errorf("서명된 PPTX는 읽기 전용입니다")
	}
	if len(operations) == 0 || len(operations) > 256 {
		return Snapshot{}, fmt.Errorf("PPTX 변경 개수 한도를 확인하세요")
	}
	if len(operations) == 1 && operations[0].Structure != nil {
		op := operations[0]
		if op.Slide != 0 || op.Run != 0 || op.ExpectedText != "" || op.Text != "" || op.Object != nil || op.Order != nil || op.Authoring != nil || op.Note != nil {
			return Snapshot{}, fmt.Errorf("슬라이드 구성 변경은 독립적으로 저장해야 합니다")
		}
		if err := s.checkSource(); err != nil {
			return Snapshot{}, err
		}
		candidate, err := slideStructureCandidate(s.data, *op.Structure)
		if err != nil {
			return Snapshot{}, err
		}
		if candidate == nil {
			return s.snapshot(), nil
		}
		return s.saveCandidate(ctx, candidate)
	}
	if len(operations) == 1 && operations[0].Authoring != nil {
		op := operations[0]
		if op.Slide < 1 || op.Slide > len(s.slides) || op.Run != 0 || op.ExpectedText != "" || op.Text != "" || op.Object != nil || op.Order != nil || op.Note != nil {
			return Snapshot{}, fmt.Errorf("슬라이드 개체 작성 요청을 확인하세요")
		}
		if err := s.checkSource(); err != nil {
			return Snapshot{}, err
		}
		candidate, err := slideAuthoringCandidate(s.data, s.slides[op.Slide-1], *op.Authoring)
		if err != nil {
			return Snapshot{}, err
		}
		if candidate == nil {
			return s.snapshot(), nil
		}
		return s.saveCandidate(ctx, candidate)
	}
	patches := make(map[string][]textRun)
	seen := make(map[[2]int]bool)
	seenObjects := make(map[[2]uint32]bool)
	seenNotes := make(map[[2]int]bool)
	type noteSizeDelta struct{ decoded, escaped int }
	noteSizeChanges := make(map[int]noteSizeDelta)
	var reorderSeen bool
	for _, op := range operations {
		if op.Structure != nil || op.Authoring != nil {
			return Snapshot{}, fmt.Errorf("슬라이드 구성과 개체 작성은 독립적으로 저장해야 합니다")
		}
		if op.Order != nil {
			if reorderSeen || op.Slide != 0 || op.Run != 0 || op.ExpectedText != "" || op.Text != "" || op.Object != nil || op.Note != nil {
				return Snapshot{}, fmt.Errorf("슬라이드 순서 요청을 확인하세요")
			}
			reorderSeen = true
			part, edits, err := slideOrderPatch(s.data, op.Order)
			if err != nil {
				return Snapshot{}, err
			}
			if len(edits) > 0 {
				patches[part] = edits
			}
			continue
		}
		if op.Slide < 1 || op.Slide > len(s.slides) {
			return Snapshot{}, fmt.Errorf("슬라이드 위치를 찾을 수 없습니다")
		}
		slide := s.slides[op.Slide-1]
		if op.Note != nil {
			key := [2]int{op.Slide, op.Note.Run}
			if seenNotes[key] || op.Run != 0 || op.ExpectedText != "" || op.Text != "" || op.Object != nil {
				return Snapshot{}, fmt.Errorf("발표자 노트 변경 요청을 확인하세요")
			}
			seenNotes[key] = true
			run, err := prepareSpeakerNote(slide, *op.Note)
			if err != nil {
				return Snapshot{}, err
			}
			if run.text != op.Note.ExpectedText {
				patches[slide.notes.name] = append(patches[slide.notes.name], run)
				delta := noteSizeChanges[op.Slide]
				delta.decoded += len(run.text) - len(op.Note.ExpectedText)
				delta.escaped += len(escapedXML(run.text)) - (run.end - run.start)
				noteSizeChanges[op.Slide] = delta
			}
			continue
		}
		if op.Object != nil {
			key := [2]uint32{uint32(op.Slide), op.Object.ID}
			if seenObjects[key] || op.Run != 0 || op.ExpectedText != "" || op.Text != "" {
				return Snapshot{}, fmt.Errorf("개체 위치 변경 요청을 확인하세요")
			}
			seenObjects[key] = true
			index := slices.IndexFunc(slide.objects, func(object objectPart) bool { return object.ID == op.Object.ID })
			if index == -1 {
				return Snapshot{}, fmt.Errorf("편집할 수 있는 개체를 찾을 수 없습니다")
			}
			object := slide.objects[index]
			if object.Geometry != op.Object.Expected {
				return Snapshot{}, ErrConflict
			}
			edits, err := geometryEdits(object, op.Object.Geometry)
			if err != nil {
				return Snapshot{}, err
			}
			if len(edits) > 0 {
				patches[slide.name] = append(patches[slide.name], edits...)
			}
			continue
		}
		key := [2]int{op.Slide, op.Run}
		if seen[key] || !validText(op.Text) {
			return Snapshot{}, fmt.Errorf("지원하지 않는 슬라이드 텍스트 변경입니다")
		}
		seen[key] = true
		if op.Run < 1 || op.Run > len(slide.runs) {
			return Snapshot{}, fmt.Errorf("텍스트 위치를 찾을 수 없습니다")
		}
		run := slide.runs[op.Run-1]
		if run.text != op.ExpectedText {
			return Snapshot{}, ErrConflict
		}
		if run.text == op.Text {
			continue
		}
		run.text = op.Text
		patches[slide.name] = append(patches[slide.name], run)
	}
	if len(noteSizeChanges) > 0 {
		var total int
		for i, slide := range s.slides {
			delta := noteSizeChanges[i+1]
			if delta.escaped != 0 && slide.notes.rawSize+delta.escaped > maxWritableNotesXML {
				return Snapshot{}, fmt.Errorf("발표자 노트의 XML 용량 한도를 확인하세요")
			}
			size := delta.decoded
			for _, run := range slide.notes.runs {
				size += len(run.text)
			}
			if size > maxNotesSlideBytes {
				return Snapshot{}, fmt.Errorf("발표자 노트의 용량 한도를 확인하세요")
			}
			total += size
		}
		if total > maxNotesDeckBytes {
			return Snapshot{}, fmt.Errorf("발표자 노트의 전체 용량 한도를 확인하세요")
		}
	}
	if err := s.checkSource(); err != nil {
		return Snapshot{}, err
	}
	if len(patches) == 0 {
		return s.snapshot(), nil
	}
	candidate, err := rewrite(s.data, patches)
	if err != nil {
		return Snapshot{}, err
	}
	return s.saveCandidate(ctx, candidate)
}

func (s *Session) saveCandidate(ctx context.Context, candidate []byte) (Snapshot, error) {
	previous := s.data
	if err := s.replaceCandidate(ctx, candidate); err != nil {
		return Snapshot{}, err
	}
	s.history.record(previous, candidate)
	return s.snapshot(), nil
}

func (s *Session) replaceCandidate(ctx context.Context, candidate []byte) error {
	_, slides, metadata, err := readPackage(candidate)
	if err != nil {
		return err
	}
	err = publish(ctx, s.filename, candidate, func(temp string) error {
		if err := s.checkSource(); err != nil {
			return err
		}
		return os.Rename(temp, s.filename)
	})
	if err != nil {
		return err
	}
	s.data, s.checksum, s.slides = candidate, sha256.Sum256(candidate), slides
	s.signed, s.size, s.layouts = metadata.signed, metadata.size, metadata.layouts
	s.revision++
	return nil
}

func validText(value string) bool {
	if len(value) > 16<<10 || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if character != '\t' && (character < 32 || character == 0xfffe || character == 0xffff) {
			return false
		}
	}
	return true
}

func rewrite(data []byte, patches map[string][]textRun) ([]byte, error) {
	original, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	if err := writer.SetComment(original.Comment); err != nil {
		return nil, err
	}
	for _, entry := range original.File {
		edits := patches[entry.Name]
		if len(edits) == 0 {
			if err := writer.Copy(entry); err != nil {
				return nil, err
			}
			continue
		}
		source, err := readPart(entry, 4<<20)
		if err != nil {
			return nil, err
		}
		header := entry.FileHeader
		target, err := writer.CreateHeader(&header)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(edits, func(a, b textRun) int { return a.start - b.start })
		position := 0
		for _, edit := range edits {
			if _, err := target.Write(source[position:edit.start]); err != nil {
				return nil, err
			}
			if edit.raw {
				// Raw patches contain validated OOXML or generated elements with escaped values.
				if _, err := io.WriteString(target, edit.text); err != nil {
					return nil, err
				}
			} else if err := xml.EscapeText(target, []byte(edit.text)); err != nil {
				return nil, err
			}
			position = edit.end
		}
		if _, err := target.Write(source[position:]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func readFile(filename string) ([]byte, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		return nil, fmt.Errorf("일반 PPTX 파일과 크기를 확인하세요")
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, actual) {
		return nil, ErrConflict
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxFileSize+1))
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("PPTX 파일 한도를 초과했습니다")
	}
	return data, err
}

func (s *Session) checkSource() error {
	data, err := readFile(s.filename)
	if err != nil || sha256.Sum256(data) != s.checksum {
		return ErrConflict
	}
	return nil
}

func publish(ctx context.Context, filename string, data []byte, replace func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(filename), ".foloom-pptx-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	syncErr := temp.Sync()
	closeErr := temp.Close()
	if err := errors.Join(syncErr, closeErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return replace(temp.Name())
}
