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
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Revision int     `json:"revision"`
	Slides   []Slide `json:"slides"`
	ReadOnly bool    `json:"readOnly"`
}
type Operation struct {
	Slide        int    `json:"slide"`
	Run          int    `json:"run"`
	ExpectedText string `json:"expectedText"`
	Text         string `json:"text"`
}
type Session struct {
	mu           sync.Mutex
	id, filename string
	revision     int
	data         []byte
	checksum     [32]byte
	slides       []slidePart
	signed       bool
	closed       bool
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
	_, slides, signed, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	return &Session{id: hex.EncodeToString(id[:]), filename: real, revision: 1,
		data: data, checksum: sha256.Sum256(data), slides: slides, signed: signed}, nil
}

func Create(ctx context.Context, filename string) (*Session, error) {
	if !filepath.IsAbs(filename) || !strings.EqualFold(filepath.Ext(filename), ".pptx") {
		return nil, fmt.Errorf("새 PPTX 파일의 절대 경로를 입력하세요")
	}
	_, slides, signed, err := readPackage(starter)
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
		checksum: sha256.Sum256(starter), slides: slides, signed: signed}, nil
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
}

func (s *Session) snapshot() Snapshot {
	slides := make([]Slide, len(s.slides))
	for i, slide := range s.slides {
		runs := make([]string, len(slide.runs))
		for j, run := range slide.runs {
			runs[j] = run.text
		}
		slides[i] = Slide{Number: i + 1, Runs: runs}
	}
	return Snapshot{ID: s.id, Name: filepath.Base(s.filename), Revision: s.revision, Slides: slides, ReadOnly: s.signed}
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
	patches := make(map[string][]textRun)
	seen := make(map[[2]int]bool)
	for _, op := range operations {
		key := [2]int{op.Slide, op.Run}
		if seen[key] || op.Slide < 1 || op.Slide > len(s.slides) || !validText(op.Text) {
			return Snapshot{}, fmt.Errorf("지원하지 않는 슬라이드 텍스트 변경입니다")
		}
		seen[key] = true
		slide := s.slides[op.Slide-1]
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
	_, slides, _, err := readPackage(candidate)
	if err != nil {
		return Snapshot{}, err
	}
	err = publish(ctx, s.filename, candidate, func(temp string) error {
		if err := s.checkSource(); err != nil {
			return err
		}
		return os.Rename(temp, s.filename)
	})
	if err != nil {
		return Snapshot{}, err
	}
	s.data, s.checksum, s.slides = candidate, sha256.Sum256(candidate), slides
	s.revision++
	return s.snapshot(), nil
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
			if err := xml.EscapeText(target, []byte(edit.text)); err != nil {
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
