package pptx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPresentationHistoryRestoresExactPackages(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.pptx")
	session, err := Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	snapshot, err := session.Snapshot()
	if err != nil || snapshot.CanUndo || snapshot.CanRedo {
		t.Fatalf("initial snapshot: %+v, %v", snapshot, err)
	}
	first := snapshot.Slides[0].Objects[0]
	moved := first.Geometry
	moved.X += 36000
	batches := [][]Operation{
		{{Slide: 1, Run: 1, ExpectedText: "제목", Text: "Updated"},
			{Slide: 1, Object: &ObjectEdit{ID: first.ID, Expected: first.Geometry, Geometry: moved}}},
		{{Structure: &SlideStructureEdit{Append: true}}},
		{{Order: []int{2, 1}}},
		{{Structure: &SlideStructureEdit{Delete: 1}}},
	}
	var files [][]byte
	recordFile := func() {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, data)
	}
	recordFile()
	for i, operations := range batches {
		snapshot, err = session.Apply(ctx, snapshot.Revision, operations)
		if err != nil || snapshot.Revision != i+2 || !snapshot.CanUndo || snapshot.CanRedo {
			t.Fatalf("apply batch %d: %+v, %v", i, snapshot, err)
		}
		recordFile()
	}

	if _, err := session.RestoreHistory(ctx, snapshot.Revision-1, "undo"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale undo: %v", err)
	}
	if err := os.WriteFile(path, files[0], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := session.RestoreHistory(ctx, snapshot.Revision, "undo"); !errors.Is(err, ErrConflict) {
		t.Fatalf("external write not detected: %v", err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, files[0]) {
		t.Fatalf("external bytes changed: %v", err)
	}
	current, err := session.Snapshot()
	if err != nil || !reflect.DeepEqual(current, snapshot) {
		t.Fatalf("history changed after failed restore: %+v, %v", current, err)
	}
	if err := os.WriteFile(path, files[len(files)-1], 0600); err != nil {
		t.Fatal(err)
	}

	restore := func(direction string, file int) {
		t.Helper()
		revision := snapshot.Revision + 1
		snapshot, err = session.RestoreHistory(ctx, snapshot.Revision, direction)
		if err != nil || snapshot.Revision != revision || snapshot.CanUndo != (file != 0) || snapshot.CanRedo != (file != len(files)-1) {
			t.Fatalf("%s step %d: %+v, %v", direction, file, snapshot, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, files[file]) {
			t.Fatalf("%s step %d changed saved bytes: %v", direction, file, err)
		}
	}
	for i := len(files) - 2; i >= 0; i-- {
		restore("undo", i)
	}
	for i := 1; i < len(files); i++ {
		restore("redo", i)
	}

	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	fresh, err := reopened.Snapshot()
	if err != nil || fresh.CanUndo || fresh.CanRedo || !reflect.DeepEqual(fresh.Slides, snapshot.Slides) {
		t.Fatalf("reopened result: %+v, %v", fresh, err)
	}
	restore("undo", len(files)-2)
	text := snapshot.Slides[1].Runs[0]
	noChange, err := session.Apply(ctx, snapshot.Revision, []Operation{{Slide: 2, Run: 1, ExpectedText: text, Text: text}})
	if err != nil || noChange.Revision != snapshot.Revision || !noChange.CanRedo {
		t.Fatalf("no-op must preserve redo: %+v, %v", noChange, err)
	}
	next, err := session.Apply(ctx, snapshot.Revision, []Operation{{Slide: 2, Run: 1, ExpectedText: text, Text: "New branch"}})
	if err != nil || next.Revision != snapshot.Revision+1 || !next.CanUndo || next.CanRedo {
		t.Fatalf("new commit must clear redo: %+v, %v", next, err)
	}
	if _, err := session.RestoreHistory(ctx, next.Revision, "redo"); err == nil {
		t.Fatal("discarded redo remained available")
	}
}

func TestPresentationHistoryBounds(t *testing.T) {
	var history presentationHistory
	for i := 0; i < maxHistoryVersions+3; i++ {
		history.record([]byte{byte(i)}, []byte{byte(i + 1)})
	}
	if len(history.versions) != maxHistoryVersions || !history.canUndo() || history.canRedo() {
		t.Fatalf("unexpected version limit: %d", len(history.versions))
	}

	history = presentationHistory{}
	full := make([]byte, MaxFileSize)
	for range 3 {
		history.record(full, full)
	}
	if len(history.versions) != maxHistoryBytes/MaxFileSize || !history.canUndo() || history.canRedo() {
		t.Fatalf("unexpected byte limit: %d", len(history.versions))
	}
}
