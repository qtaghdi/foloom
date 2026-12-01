package xlsx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateUsesFreshHistoryWhenDestinationIsReused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.XLSX")
	workbook, err := Create(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := workbook.Apply(1, "human", []Operation{{Type: "set_cell", Sheet: "Sheet1", Cell: "A1", Value: "old generation"}}); err != nil || got.Revision != 2 {
		t.Fatalf("edit revision got %d, %v", got.Revision, err)
	}
	if _, err := workbook.RestoreHistory(2, "human", "undo"); err != nil {
		t.Fatal(err)
	}
	_ = workbook.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	workbook, err = Create(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	_ = workbook.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if snapshot := reopened.Snapshot(); snapshot.Revision != 1 || snapshot.CanUndo || snapshot.CanRedo {
		t.Fatalf("unexpected old history %+v", snapshot)
	}
}

func TestCreateDoesNotPublishCancelledWorkbookOrReplaceSymlink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.xlsx")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Create(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("destination exists after cancellation", err)
	}
	target := filepath.Join(filepath.Dir(path), "nonexistent.xlsx")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(context.Background(), path); !errors.Is(err, os.ErrExist) {
		t.Fatal("symlink was not treated as an existing destination", err)
	}
	if got, err := os.Readlink(path); got != target || err != nil {
		t.Fatalf("destination symlink changed to %q, %v", got, err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("symlink target unexpectedly exists", err)
	}
}
