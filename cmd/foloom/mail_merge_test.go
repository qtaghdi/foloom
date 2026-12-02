package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qtaghdi/foloom/internal/formats/docx"
	"github.com/xuri/excelize/v2"
)

const mergeParagraph = `<w:p><w:r><w:t xml:space="preserve">받는 분: </w:t></w:r>` +
	`<w:fldSimple w:instr=" MERGEFIELD &quot;Full name&quot; \* MERGEFORMAT "><w:r><w:rPr><w:b/></w:rPr><w:t>«Full name»</w:t></w:r></w:fldSimple>` +
	`<w:r><w:t xml:space="preserve"> / </w:t></w:r>` +
	`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> MERGE</w:instrText></w:r>` +
	`<w:r><w:instrText xml:space="preserve">FIELD Address </w:instrText></w:r>` +
	`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>«Address»</w:t></w:r>` +
	`<w:r><w:fldChar w:fldCharType="end"/></w:r>` +
	`<w:r><w:t xml:space="preserve"> / unchanged</w:t></w:r></w:p>`

func TestMailMergeCSVAndXLSX(t *testing.T) {
	for _, ext := range []string{"csv", "xlsx"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			plan := mailMergePlan{
				Template: filepath.Join(dir, "template.docx"), Data: filepath.Join(dir, "recipient."+ext),
				Output:   filepath.Join(dir, "result"),
				Mappings: []docx.MailMergeBinding{{Field: "Full name", Column: "이름"}, {Field: "Address", Column: "주소"}},
			}
			mergeTemplateFile(t, plan.Template, mergeParagraph)
			if ext == "csv" {
				if err := os.WriteFile(plan.Data, []byte("\ufeff이름,주소\n한 & <둘>,\"서울\n101호\"\n셋,\n"), 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				wb := excelize.NewFile()
				defer wb.Close()
				plan.Sheet = "수신인"
				if _, err := wb.NewSheet(plan.Sheet); err != nil {
					t.Fatal(err)
				}
				for i, row := range [][]any{{"이름", "주소"}, {"한 & <둘>", "서울\n101호"}, {"셋"}} {
					if err := wb.SetSheetRow(plan.Sheet, fmt.Sprintf("A%d", i+1), &row); err != nil {
						t.Fatal(err)
					}
				}
				if err := wb.SaveAs(plan.Data); err != nil {
					t.Fatal(err)
				}
			}
			beforeTemplate := mergeReadFile(t, plan.Template)
			beforeData := mergeReadFile(t, plan.Data)
			manifest := filepath.Join(dir, "plan.json")
			var stdout, stderr bytes.Buffer
			missing := plan
			missing.Mappings = []docx.MailMergeBinding{{Field: "Full name", Column: "이름"}, {Field: "Full name", Column: "주소"}}
			writeMergeManifest(t, manifest, missing)
			if code := run([]string{"merge-docx", "-preview", manifest}, &stdout, &stderr); code != 1 ||
				!strings.Contains(stdout.String(), "duplicate mapping") || !strings.Contains(stdout.String(), "missing mapping") {
				t.Fatalf("invalid mapping must be reported: %d %s %s", code, &stdout, &stderr)
			}
			stdout.Reset()
			stderr.Reset()
			if code := run([]string{"merge-docx", manifest}, &stdout, &stderr); code != 1 ||
				strings.Contains(stdout.String(), "한 &") || !strings.Contains(stdout.String(), "duplicate mapping") {
				t.Fatalf("invalid apply must be rejected without printing row contents: %d %s %s", code, &stdout, &stderr)
			}
			if _, err := os.Stat(plan.Output); !os.IsNotExist(err) {
				t.Fatalf("invalid apply created output: %v", err)
			}
			stdout.Reset()
			stderr.Reset()
			writeMergeManifest(t, manifest, plan)
			if code := run([]string{"merge-docx", "-preview", manifest}, &stdout, &stderr); code != 0 {
				t.Fatalf("preview: %d %s %s", code, &stdout, &stderr)
			}
			var preview docx.MailMergePreview
			if err := json.Unmarshal(stdout.Bytes(), &preview); err != nil || preview.Rows != 2 || len(preview.Mappings) != 2 || preview.Mappings[0].Column != "이름" ||
				preview.FirstRow["Full name"] != "한 & <둘>" || preview.FirstRow["Address"] != "서울\n101호" {
				t.Fatalf("unexpected preview: %s (%v)", &stdout, err)
			}
			if _, err := os.Stat(plan.Output); !os.IsNotExist(err) {
				t.Fatalf("preview created output: %v", err)
			}
			stdout.Reset()
			if code := run([]string{"merge-docx", manifest}, &stdout, &stderr); code != 0 {
				t.Fatalf("generate: %d %s %s", code, &stdout, &stderr)
			}
			want := []string{"받는 분: 한 & <둘> / 서울\n101호 / unchanged", "받는 분: 셋 /  / unchanged"}
			for i, text := range want {
				output := filepath.Join(plan.Output, fmt.Sprintf("%03d.docx", i+1))
				session, err := docx.Open(context.Background(), output)
				if err != nil {
					t.Fatal(err)
				}
				got, err := session.Snapshot(context.Background())
				if err != nil || len(got.Blocks) != 1 || got.Blocks[0].Paragraph == nil || mergeParagraphText(got.Blocks[0].Paragraph) != text {
					t.Fatalf("open output %d, want %q, got %+v, %v", i+1, text, got.Blocks, err)
				}
				originalParts, generatedParts := mergeParts(t, plan.Template), mergeParts(t, output)
				for name, body := range originalParts {
					if name != "word/document.xml" && !bytes.Equal(body, generatedParts[name]) {
						t.Fatalf("package part %s was modified", name)
					}
				}
				xml := generatedParts["word/document.xml"]
				if bytes.Contains(xml, []byte("MERGEFIELD")) || bytes.Contains(xml, []byte("fldChar")) || !bytes.Contains(xml, []byte("<w:b/>")) {
					t.Fatalf("field code was not flattened or formatting lost: %s", xml)
				}
			}
			if code := run([]string{"merge-docx", manifest}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "new directory") {
				t.Fatalf("existing output was not rejected: %d %s", code, &stderr)
			}
			if !bytes.Equal(beforeTemplate, mergeReadFile(t, plan.Template)) || !bytes.Equal(beforeData, mergeReadFile(t, plan.Data)) {
				t.Fatal("source bytes changed")
			}
		})
	}
}

func TestMailMergeWriterRoundTrip(t *testing.T) {
	if os.Getenv("FOLOOM_TEST_LIBREOFFICE") != "1" {
		t.Skip("set FOLOOM_TEST_LIBREOFFICE=1 to run Writer round trips")
	}
	writer, err := exec.LookPath("soffice")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	plan := mailMergePlan{
		Template: filepath.Join(dir, "template.docx"), Data: filepath.Join(dir, "recipients.csv"), Output: filepath.Join(dir, "merged"),
		Mappings: []docx.MailMergeBinding{{Field: "Full name", Column: "Name"}, {Field: "Address", Column: "Address"}},
	}
	mergeTemplateFile(t, plan.Template, mergeParagraph)
	if err := os.WriteFile(plan.Data, []byte("Name,Address\n최서연,서울\n김민준,대구\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "plan.json")
	writeMergeManifest(t, manifest, plan)
	if _, err := performMailMerge(manifest, false); err != nil {
		t.Fatal(err)
	}
	profile := (&url.URL{Scheme: "file", Path: filepath.Join(dir, "profile")}).String()
	resaved := filepath.Join(dir, "writer")
	if err := os.Mkdir(resaved, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, writer, "-env:UserInstallation="+profile, "--headless", "--convert-to", "docx:Office Open XML Text",
		"--outdir", resaved, filepath.Join(plan.Output, "001.docx"), filepath.Join(plan.Output, "002.docx"))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Writer could not resave results: %v %s", err, output)
	}
	for i, want := range []string{"받는 분: 최서연 / 서울 / unchanged", "받는 분: 김민준 / 대구 / unchanged"} {
		file := filepath.Join(resaved, fmt.Sprintf("%03d.docx", i+1))
		check, err := docx.Open(ctx, file)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := check.Snapshot(ctx)
		if err != nil || len(snapshot.Blocks) != 1 || snapshot.Blocks[0].Paragraph == nil ||
			mergeParagraphText(snapshot.Blocks[0].Paragraph) != want {
			t.Fatalf("Writer round trip row %d: %+v (%v)", i+1, snapshot.Blocks, err)
		}
		if bytes.Contains(mergeParts(t, file)["word/document.xml"], []byte("MERGEFIELD")) {
			t.Fatal("Writer round trip reintroduced a MERGEFIELD")
		}
	}
}

func TestMailMergeRefusesLockedFieldsAndSavedData(t *testing.T) {
	for _, test := range []struct{ name, xml, want string }{
		{"locked", strings.Replace(mergeParagraph, "<w:fldSimple ", `<w:fldSimple w:fldLock="true" `, 1), "locked"},
		{"unsupported switch", strings.Replace(mergeParagraph, "MERGEFORMAT", "unsupported", 1), "unsupported"},
		{"saved data", mergeParagraph + "<w:mailMerge/>", "disconnected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			template := filepath.Join(t.TempDir(), "template.docx")
			mergeTemplateFile(t, template, test.xml)
			if _, _, err := docx.PreviewMailMerge(template, []string{"A"}, [][]string{{"row"}}, nil); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}

func mergeParagraphText(p *docx.Paragraph) string {
	var text strings.Builder
	for _, run := range p.Runs {
		text.WriteString(run.Text)
	}
	return text.String()
}

func writeMergeManifest(t *testing.T, path string, plan mailMergePlan) {
	t.Helper()
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func mergeReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mergeParts(t *testing.T, path string) map[string][]byte {
	t.Helper()
	content := mergeReadFile(t, path)
	zr, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, part := range zr.File {
		r, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		parts[part.Name], err = io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return parts
}

func mergeTemplateFile(t *testing.T, path, paragraph string) {
	t.Helper()
	seed := filepath.Join(t.TempDir(), "seed.docx")
	if _, err := docx.Create(context.Background(), seed, []docx.InitialBlock{{Type: "paragraph", Text: "initial"}}); err != nil {
		t.Fatal(err)
	}
	parts := mergeParts(t, seed)
	const plain = `<w:p><w:r><w:t xml:space="preserve">initial</w:t></w:r></w:p>`
	parts["word/document.xml"] = bytes.Replace(parts["word/document.xml"], []byte(plain), []byte(paragraph), 1)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, bytes := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bytes); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}
