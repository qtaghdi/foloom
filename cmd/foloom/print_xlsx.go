package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

const printXLSXUsage = "foloom print-xlsx <source.xlsx> <new-target.pdf>"

func runPrintXLSX(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, printXLSXUsage)
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintln(stderr, printXLSXUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := xlsx.ExportPrintPDF(ctx, args[0], args[1]); err != nil {
		fmt.Fprintf(stderr, "PDF 출력 실패: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "새 PDF를 만들었습니다. Calc의 수식 계산과 페이지 출력을 확인하세요.")
	return 0
}
