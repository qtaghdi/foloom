package docx

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestCommentLocationsUseOnlyVerifiedRangesAndPoints(t *testing.T) {
	const plain = `<w:r><w:t>text</w:t></w:r>`
	ref := func(id int) string { return fmt.Sprintf(`<w:r><w:commentReference w:id="%d"/></w:r>`, id) }
	from := func(id int) string { return fmt.Sprintf(`<w:commentRangeStart w:id="%d"/>`, id) }
	to := func(id int) string { return fmt.Sprintf(`<w:commentRangeEnd w:id="%d"/>`, id) }
	p := func(markup string) string { return "<w:p>" + markup + "</w:p>" }
	body := p(plain+ref(0)) + p(from(1)+plain+to(1)) +
		`<w:tbl><w:tr><w:tc>` + p(from(2)+plain+to(2)+ref(2)) + `</w:tc><w:tc>` + p(plain+ref(3)) + `</w:tc></w:tr></w:tbl>` +
		p(from(4)+plain+to(4)+ref(4)) + p(plain+ref(4)) + p(from(5)+plain+ref(5)) +
		p(`<w:ins w:id="2" w:author="QA">`+ref(6)+`</w:ins>`) + p(from(7)+plain) + p(plain+to(7)+ref(7))
	_, filename := withDocument(t, bodyXML(body))
	var comments strings.Builder
	comments.WriteString(`<w:comments xmlns:w="` + wordNS + `">`)
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&comments, `<w:comment w:id="%d" w:author="QA">%s</w:comment>`, i, p(plain))
	}
	comments.WriteString(`</w:comments>`)
	rels := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="comments" Type="` + officeRelNS + `/comments" Target="comments.xml"/></Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		"word/comments.xml": []byte(comments.String()), documentRelationships: rels,
	})
	original := fileBytes(t, filename)
	s, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	view := mustSnapshot(t, s)
	want := []struct{ id, reason string }{
		{view.Blocks[0].Paragraph.ID, ""}, {"", "missing_reference"},
		{view.Blocks[2].Rows[0].Cells[0].Paragraphs[0].ID, ""}, {view.Blocks[2].Rows[0].Cells[1].Paragraphs[0].ID, ""},
		{"", "ambiguous_markers"}, {"", "invalid_range"}, {"", "unsupported_story"}, {view.Blocks[7].Paragraph.ID, ""},
	}
	if len(view.Comments) != len(want) {
		t.Fatal(view.Comments)
	}
	for i, comment := range view.Comments {
		if comment.ParagraphID != want[i].id || comment.LocationUnavailable != want[i].reason {
			t.Fatalf("comment %d location %+v, want %+v", i, comment, want[i])
		}
	}
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("reading locations rewrote the original")
	}
}
