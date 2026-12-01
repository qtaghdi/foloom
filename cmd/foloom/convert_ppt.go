package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/qtaghdi/foloom/internal/formats/ppt"
)

const pptConversionUsage = "foloom convert-ppt <source.ppt> <new-target.pptx>"

func runPPTConversion(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, pptConversionUsage)
		return 0
	}
	if len(args) != 2 {
		fmt.Fprintln(stderr, pptConversionUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := ppt.Convert(ctx, args[0], args[1]); err != nil {
		fmt.Fprintf(stderr, "PPT 변환 실패: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "새 PPTX 파일을 만들었습니다. 원본 PPT는 그대로입니다.")
	fmt.Fprintln(stdout, "변환한 파일에서 글꼴, 배치, 효과 및 내장 개체를 확인하세요.")
	return 0
}
