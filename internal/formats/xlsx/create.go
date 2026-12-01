package xlsx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Create prepares a blank workbook and installs it only if the destination is absent.
func Create(ctx context.Context, path string) (*Session, error) {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".xlsx") {
		return nil, fmt.Errorf("new workbook path must be an absolute .xlsx path")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path = filepath.Clean(path)
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("resolve workbook destination directory: %w", err)
	}
	path = filepath.Join(dir, filepath.Base(path))
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err != nil {
			return nil, fmt.Errorf("check workbook destination: %w", err)
		}
		return nil, fmt.Errorf("create workbook without overwrite: %w", os.ErrExist)
	}

	file := excelize.NewFile()
	opened := false
	defer func() {
		if !opened {
			_ = file.Close()
		}
	}()
	// An earlier file may have left a history sidecar at this path. Give each
	// blank workbook distinct bytes so that its revision cannot match old history.
	if err := file.SetDocProps(&excelize.DocProperties{Identifier: randomID()}); err != nil {
		return nil, fmt.Errorf("initialize workbook properties: %w", err)
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("serialize blank workbook: %w", err)
	}
	content := buffer.Bytes()
	limits := defaultPackageLimits()
	if err := validateWorkbookBytes(content, limits); err != nil {
		return nil, fmt.Errorf("validate blank workbook: %w", err)
	}
	dimensions, err := inspectSheetDimensions(file)
	if err != nil {
		return nil, err
	}
	session := &Session{
		currentHash:   hashBytes(content),
		persistence:   diskPersistence(),
		id:            randomID(),
		path:          path,
		file:          file,
		revision:      1,
		subscribers:   make(map[chan Event]struct{}),
		dimensions:    dimensions,
		historyStore:  newHistoryStore(path),
		packageLimits: limits,
		historyLimits: defaultHistoryLimits(),
	}
	unlock, err := session.acquireWriteLock()
	if err != nil {
		return nil, err
	}
	defer unlock()

	tmp, err := os.CreateTemp(dir, ".document-workspace-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("prepare blank workbook: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(content); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("write blank workbook: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		return nil, fmt.Errorf("create workbook without overwrite: %w", err)
	}
	opened = true
	return session, nil
}
