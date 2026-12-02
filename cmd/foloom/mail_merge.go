package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/qtaghdi/foloom/internal/formats/docx"
	"github.com/qtaghdi/foloom/internal/formats/xlsx"
)

const mailMergeUsage = "foloom merge-docx [-preview] <absolute-plan.json>"

type mailMergePlan struct {
	Template string                  `json:"template"`
	Data     string                  `json:"data"`
	Sheet    string                  `json:"sheet,omitempty"`
	Output   string                  `json:"output,omitempty"`
	Mappings []docx.MailMergeBinding `json:"mappings"`
}

func runMailMerge(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("merge-docx", flag.ContinueOnError)
	flags.SetOutput(stderr)
	previewOnly := flags.Bool("preview", false, "show fields, column mappings and first row without writing files")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: "+mailMergeUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 || !filepath.IsAbs(flags.Arg(0)) {
		flags.Usage()
		return 2
	}
	preview, err := performMailMerge(flags.Arg(0), *previewOnly)
	if err != nil {
		fmt.Fprintf(stderr, "merge DOCX: %v\n", err)
		return 1
	}
	if *previewOnly || len(preview.Problems) > 0 {
		if !*previewOnly {
			clear(preview.FirstRow)
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(preview); err != nil {
			fmt.Fprintf(stderr, "write preview: %v\n", err)
			return 1
		}
		if len(preview.Problems) > 0 {
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "메일 머지 완료: %d DOCX\n", preview.Rows)
	}
	return 0
}

func performMailMerge(path string, previewOnly bool) (docx.MailMergePreview, error) {
	var preview docx.MailMergePreview
	var plan mailMergePlan
	planFile, err := readLocalMergeFile(path, 64<<10)
	if err != nil {
		return preview, err
	}
	dec := json.NewDecoder(strings.NewReader(planFile))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&plan); err != nil {
		return preview, fmt.Errorf("decode plan: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return preview, fmt.Errorf("plan must contain exactly one JSON object")
	}
	if !filepath.IsAbs(plan.Template) || !strings.EqualFold(filepath.Ext(plan.Template), ".docx") ||
		!filepath.IsAbs(plan.Data) || !previewOnly && !filepath.IsAbs(plan.Output) {
		return preview, fmt.Errorf("template, data, and output must use absolute paths and template must be DOCX")
	}
	var table [][]string
	switch strings.ToLower(filepath.Ext(plan.Data)) {
	case ".csv":
		if plan.Sheet != "" {
			return preview, fmt.Errorf("sheet can only be used with XLSX")
		}
		table, err = readMergeCSV(plan.Data)
	case ".xlsx":
		table, err = xlsx.ReadLocalTable(plan.Data, plan.Sheet, docx.MailMergeMaxRows+1, docx.MailMergeMaxColumns)
		if err == nil && len(table) > 0 {
			for i := 1; i < len(table); i++ {
				if len(table[i]) > len(table[0]) {
					return preview, fmt.Errorf("XLSX data row %d extends past the header", i)
				}
				padded := make([]string, len(table[0]))
				copy(padded, table[i])
				table[i] = padded
			}
		}
	default:
		return preview, fmt.Errorf("data must be a local CSV or XLSX")
	}
	if err != nil {
		return preview, err
	}
	if len(table) < 2 {
		return preview, fmt.Errorf("data needs a header and at least one row")
	}
	preview, batch, err := docx.PreviewMailMerge(plan.Template, table[0], table[1:], plan.Mappings)
	if err != nil || previewOnly || batch == nil {
		return preview, err
	}
	return preview, publishMailMerge(plan.Output, batch)
}

func readLocalMergeFile(path string, limit int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return "", fmt.Errorf("expected a regular local file no larger than %d bytes", limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return "", fmt.Errorf("local file grew past %d bytes", limit)
	}
	return string(b), err
}

func readMergeCSV(path string) ([][]string, error) {
	content, err := readLocalMergeFile(path, 4<<20)
	if err != nil {
		return nil, err
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
	var table [][]string
	for {
		row, err := reader.Read()
		if err == io.EOF {
			return table, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV: %w", err)
		}
		if len(row) > docx.MailMergeMaxColumns || len(table) >= docx.MailMergeMaxRows+1 {
			return nil, fmt.Errorf("CSV exceeds %d data rows or %d columns", docx.MailMergeMaxRows, docx.MailMergeMaxColumns)
		}
		table = append(table, row)
	}
}

// Validate the whole batch before reserving a private directory. Hard links
// publish validated files without replacing a file that might appear there.
func publishMailMerge(output string, batch *docx.MailMergeBatch) (err error) {
	output = filepath.Clean(output)
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return fmt.Errorf("output must be a new directory")
	}
	staging, err := os.MkdirTemp(filepath.Dir(output), ".foloom-merge-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	var names []string
	if err := batch.Generate(func(row int, bytes []byte) error {
		name := fmt.Sprintf("%03d.docx", row)
		if err := os.WriteFile(filepath.Join(staging, name), bytes, 0600); err != nil {
			return err
		}
		names = append(names, name)
		return nil
	}); err != nil {
		return err
	}
	if err := os.Mkdir(output, 0700); err != nil {
		return err
	}
	published := []string{}
	defer func() {
		if err != nil {
			for _, path := range published {
				_ = os.Remove(path)
			}
			_ = os.Remove(output)
		}
	}()
	for _, name := range names {
		path := filepath.Join(output, name)
		if err := os.Link(filepath.Join(staging, name), path); err != nil {
			return err
		}
		published = append(published, path)
	}
	return nil
}
