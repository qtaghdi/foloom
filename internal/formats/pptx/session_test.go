package pptx

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCreateAndSavePresentation(t *testing.T) {
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "발표 자료.pptx")
	session, err := Create(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	before, err := session.Snapshot()
	if err != nil || len(before.Slides) != 1 || !reflect.DeepEqual(before.Slides[0].Runs, []string{"제목", "내용"}) {
		t.Fatalf("unexpected starter: %+v %v", before, err)
	}
	wantSize := SlideSize{WidthEMU: 10080625, HeightEMU: 5670550}
	if before.SlideSize == nil || *before.SlideSize != wantSize {
		t.Fatalf("expected starter slide size %+v, got %+v", wantSize, before.SlideSize)
	}
	if _, err := Create(ctx, filename); err == nil {
		t.Fatal("create overwrote an existing file")
	}
	edits := []Operation{
		{Slide: 1, Run: 1, ExpectedText: "제목", Text: "제목 <&>"},
		{Slide: 1, Run: 2, ExpectedText: "내용", Text: "검증"},
	}
	rejected := append(append([]Operation{}, edits...), Operation{Slide: 2, Run: 1, Text: "wrong"})
	if _, err := session.Apply(ctx, before.Revision, rejected); err == nil {
		t.Fatal("invalid batch was accepted")
	}
	unchanged, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(unchanged, starter) {
		t.Fatal("invalid batch changed the file")
	}
	after, err := session.Apply(ctx, before.Revision, edits)
	if err != nil || after.Revision != before.Revision+1 {
		t.Fatalf("apply: %+v %v", after, err)
	}
	if after.SlideSize == nil || *after.SlideSize != wantSize {
		t.Fatalf("slide size changed after text edit: %+v", after.SlideSize)
	}
	for _, edit := range edits {
		if after.Slides[0].Runs[edit.Run-1] != edit.Text {
			t.Fatalf("wrong text: %+v", after)
		}
	}
	if _, err := session.Apply(ctx, before.Revision, edits); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	data, err := session.Download(ctx, after.Revision)
	if err != nil {
		t.Fatal(err)
	}
	verifyOtherParts(t, starter, data)
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, _ := reopened.Snapshot()
	if !reflect.DeepEqual(persisted.Slides, after.Slides) {
		t.Fatalf("reopen: %+v", persisted)
	}

	if err := os.WriteFile(filename, starter, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Download(ctx, after.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("externally replaced file: %v", err)
	}
}

func verifyOtherParts(t *testing.T, before, after []byte) {
	t.Helper()
	original, err := zip.NewReader(bytes.NewReader(before), int64(len(before)))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := zip.NewReader(bytes.NewReader(after), int64(len(after)))
	if err != nil {
		t.Fatal(err)
	}
	if len(original.File) != len(saved.File) {
		t.Fatal("part count changed")
	}
	for index, beforeFile := range original.File {
		afterFile := saved.File[index]
		if afterFile.Name != beforeFile.Name {
			t.Fatalf("part moved: %s", beforeFile.Name)
		}
		if beforeFile.Name == "ppt/slides/slide1.xml" {
			continue
		}
		first, err := readPart(beforeFile, MaxFileSize)
		if err != nil {
			t.Fatal(err)
		}
		second, err := readPart(afterFile, MaxFileSize)
		if err != nil || !bytes.Equal(first, second) {
			t.Fatalf("unrelated part changed: %s", beforeFile.Name)
		}
	}
}
