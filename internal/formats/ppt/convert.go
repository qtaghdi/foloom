// Package ppt imports legacy PowerPoint presentations without modifying their sources.
package ppt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

const (
	maxFileBytes      = 100 << 20
	conversionTimeout = time.Minute
)

var compoundFileSignature = []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1}

// Convert creates a new PPTX from a PowerPoint 97–2003 document using LibreOffice.
func Convert(ctx context.Context, source, destination string) error {
	return convert(ctx, source, destination, runLibreOffice)
}

func convert(ctx context.Context, source, destination string, run func(context.Context, string) error) error {
	if !strings.EqualFold(filepath.Ext(source), ".ppt") || !strings.EqualFold(filepath.Ext(destination), ".pptx") {
		return errors.New("원본 경로는 .ppt, 출력 경로는 .pptx 확장자여야 합니다")
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("출력 경로 확인: %w", err)
	}
	directory, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return fmt.Errorf("출력 폴더 확인: %w", err)
	}
	destination = filepath.Join(directory, filepath.Base(destination))
	if _, err := os.Lstat(destination); err == nil {
		return errors.New("출력 경로에 이미 파일이 있습니다. 새 경로를 지정하세요")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("출력 경로 확인: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	stage, err := os.MkdirTemp(directory, ".foloom-ppt-")
	if err != nil {
		return fmt.Errorf("변환 작업 폴더 생성: %w", err)
	}
	defer os.RemoveAll(stage)

	if err := stageSource(source, filepath.Join(stage, "presentation.ppt")); err != nil {
		return fmt.Errorf("PPT 원본 읽기: %w", err)
	}
	if err := localoffice.PrepareProfile(stage); err != nil {
		return fmt.Errorf("LibreOffice 임시 프로필 설정: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, conversionTimeout)
	defer cancel()
	if err := run(ctx, stage); err != nil {
		return err
	}

	result := filepath.Join(stage, "presentation.pptx")
	if err := validateOutput(result); err != nil {
		return fmt.Errorf("LibreOffice가 유효한 PPTX를 만들지 못했습니다: %w", err)
	}
	if err := syncOutput(result); err != nil {
		return fmt.Errorf("PPTX 저장 준비: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Link publishes the complete file in one step and cannot replace an existing path.
	if err := os.Link(result, destination); errors.Is(err, os.ErrExist) {
		return errors.New("출력 경로에 이미 파일이 있습니다. 새 경로를 지정하세요")
	} else if err != nil {
		return fmt.Errorf("새 PPTX 저장: %w", err)
	}
	return nil
}

func stageSource(source, destination string) error {
	if info, err := os.Stat(source); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return errors.New("일반 파일을 지정하세요")
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < 512 || info.Size() > maxFileBytes {
		return errors.New("512바이트 이상 100 MiB 이하의 일반 PPT 파일을 지정하세요")
	}
	header := make([]byte, len(compoundFileSignature))
	if _, err := io.ReadFull(input, header); err != nil {
		return err
	}
	if !bytes.Equal(header, compoundFileSignature) {
		return errors.New("PowerPoint 97–2003 바이너리 파일이 아닙니다")
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// LibreOffice only sees this private copy, including when it attempts to lock it.
	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	size, writeErr := io.Copy(output, io.LimitReader(input, maxFileBytes+1))
	if err := errors.Join(writeErr, output.Close()); err != nil {
		return err
	}
	if size != info.Size() {
		return errors.New("복사하는 동안 원본 크기가 바뀌었습니다")
	}
	return nil
}

func runLibreOffice(ctx context.Context, stage string) error {
	executable, err := localoffice.Executable()
	if err != nil {
		return errors.New("LibreOffice를 설치하고 soffice를 PATH에 추가하세요")
	}
	command := exec.CommandContext(ctx, executable,
		localoffice.ProfileArgument(stage),
		"--headless", "--infilter=MS PowerPoint 97",
		"--convert-to", "pptx:Impress MS PowerPoint 2007 XML",
		"--outdir", stage, filepath.Join(stage, "presentation.ppt"),
	)
	command.Dir = stage
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("LibreOffice 변환 중단: %w", ctx.Err())
		}
		// LibreOffice diagnostics can include document paths or content.
		return fmt.Errorf("LibreOffice 변환 실패: %w", err)
	}
	return nil
}

func syncOutput(path string) error {
	output, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := output.Chmod(0o600); err != nil {
		output.Close()
		return err
	}
	return errors.Join(output.Sync(), output.Close())
}
