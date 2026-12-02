package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/qtaghdi/foloom/internal/formats/docx"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

const printXLSXUsage = "foloom print-xlsx <source.xlsx> <new-target.pdf>"
const printDOCXUsage = "foloom print-docx <source.docx> <new-target.pdf>"

func runPrintXLSX(args []string, stdout, stderr io.Writer) int {
	return runOfficePrint(args, stdout, stderr, printXLSXUsage,
		"새 PDF를 만들었습니다. Calc의 수식 계산과 페이지 출력을 확인하세요.", xlsx.ExportPrintPDF)
}

func runPrintDOCX(args []string, stdout, stderr io.Writer) int {
	return runOfficePrint(args, stdout, stderr, printDOCXUsage,
		"새 PDF를 만들었습니다. Writer의 쪽 번호와 문서 배치를 확인하세요.", docx.ExportPrintPDF)
}

func runOfficePrint(args []string, stdout, stderr io.Writer, usage, success string, export func(context.Context, string, string) error) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, usage)
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := export(ctx, args[0], args[1]); err != nil {
		fmt.Fprintf(stderr, "PDF 출력 실패: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, success)
	return 0
}
