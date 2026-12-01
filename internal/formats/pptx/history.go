package pptx

import (
	"context"
	"fmt"
	"os"
)

const (
	maxHistoryVersions = 9
	maxHistoryBytes    = 64 << 20
)

type presentationHistory struct {
	versions [][]byte
	cursor   int
}

func (h *presentationHistory) canUndo() bool { return h.cursor > 0 }
func (h *presentationHistory) canRedo() bool { return h.cursor+1 < len(h.versions) }

func (h *presentationHistory) record(previous, current []byte) {
	if len(h.versions) == 0 {
		h.versions = append(h.versions, previous)
	}
	clear(h.versions[h.cursor+1:])
	h.versions = append(h.versions[:h.cursor+1], current)

	total := 0
	for _, version := range h.versions {
		total += cap(version)
	}
	first := 0
	for len(h.versions)-first > 1 && (len(h.versions)-first > maxHistoryVersions || total > maxHistoryBytes) {
		total -= cap(h.versions[first])
		first++
	}
	clear(h.versions[:first])
	h.versions = h.versions[first:]
	h.cursor = len(h.versions) - 1
}

// RestoreHistory writes a previously validated package as a new revision of
// this session. The history cursor changes only after publication succeeds.
func (s *Session) RestoreHistory(ctx context.Context, revision int, direction string) (Snapshot, error) {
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

	cursor := s.history.cursor
	switch direction {
	case "undo":
		if !s.history.canUndo() {
			return Snapshot{}, fmt.Errorf("실행 취소할 변경 없음")
		}
		cursor--
	case "redo":
		if !s.history.canRedo() {
			return Snapshot{}, fmt.Errorf("다시 실행할 변경 없음")
		}
		cursor++
	default:
		return Snapshot{}, fmt.Errorf("실행 취소 또는 다시 실행 요청을 확인하세요")
	}
	if err := s.checkSource(); err != nil {
		return Snapshot{}, err
	}
	if err := s.replaceCandidate(ctx, s.history.versions[cursor]); err != nil {
		return Snapshot{}, err
	}
	s.history.cursor = cursor
	return s.snapshot(), nil
}
