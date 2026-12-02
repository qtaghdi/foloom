package docx

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

const equationBefore = `<w:p><w:r><w:t>Before</w:t></w:r></w:p>`
const equationAfter = `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>After</w:t></w:r></w:p>`
const displayEquationPayload = `<m:oMath><m:rad><m:radPr><m:degHide m:val="1"/></m:radPr><m:deg/><m:e><m:r><m:t>129</m:t></m:r></m:e></m:rad></m:oMath>`
const displayEquationParagraph = `<w:p><w:pPr><w:jc w:val="right"/></w:pPr><w:r><w:rPr/></w:r><m:oMathPara xmlns:m="` + mathNS + `"><m:oMathParaPr><m:jc m:val="right"/></m:oMathParaPr>` + displayEquationPayload + `</m:oMathPara></w:p>`

func displayEquationRun(view Snapshot, index int) Run {
	for _, run := range view.Blocks[index].Paragraph.Runs {
		if run.Object != nil && run.Object.Kind == "math" {
			return run
		}
	}
	return Run{}
}

func equationMove(id, direction string) Operation {
	return Operation{Type: "update_math", TargetID: id, Math: &MathEdit{Action: "move_display_" + direction}}
}

func TestWriterDisplayEquationMovesItsWholeParagraph(t *testing.T) {
	ctx := context.Background()
	separation := "\n  "
	session, path := withDocument(t, bodyXML(equationBefore+separation+displayEquationParagraph+separation+equationAfter))
	original := fileBytes(t, path)
	start := mustSnapshot(t, session)
	run := displayEquationRun(start, 1)
	if run.Object == nil || !run.Object.MoveDisplayMathUp || !run.Object.MoveDisplayMathDown {
		t.Fatalf("display equation has no movement options: %+v", run.Object)
	}
	apply := func(session *Session, view Snapshot, operation Operation) (Snapshot, error) {
		t.Helper()
		return session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{operation}}, "human")
	}
	moved, err := apply(session, start, equationMove(run.ID, "up"))
	if err != nil {
		t.Fatal(err)
	}
	if moved.Revision != start.Revision+1 || moved.Sequence != start.Sequence+1 ||
		string(session.pkg.document) != bodyXML(displayEquationParagraph+separation+equationBefore+separation+equationAfter) {
		t.Fatal("move did not swap exactly the original paragraphs")
	}
	if _, err := apply(session, start, equationMove(run.ID, "down")); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision was not rejected: %v", err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	atTop := mustSnapshot(t, reopened)
	topEquation := displayEquationRun(atTop, 0)
	if topEquation.Object == nil || topEquation.Object.MoveDisplayMathUp || !topEquation.Object.MoveDisplayMathDown || topEquation.Object.SquareRoot != "129" {
		t.Fatalf("wrong fresh capabilities or value: %+v", topEquation.Object)
	}
	if _, err := apply(reopened, atTop, equationMove(topEquation.ID, "down")); err != nil {
		t.Fatal(err)
	}
	if string(reopened.pkg.document) != bodyXML(equationBefore+separation+displayEquationParagraph+separation+equationAfter) {
		t.Fatal("moving down did not restore the original paragraph order")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(original, fileBytes(t, path)) {
		t.Fatal("undo did not restore exact package bytes")
	}
}

func TestWriterDisplayEquationRejectsProtectedMoves(t *testing.T) {
	for _, test := range []struct {
		name, before, equation, after string
	}{
		{"inline", equationBefore, `<w:p xmlns:m="` + mathNS + `">` + displayEquationPayload + `</w:p>`, equationAfter},
		{"multiple", equationBefore, strings.Replace(displayEquationParagraph, "</m:oMathPara>", displayEquationPayload+"</m:oMathPara>", 1), equationAfter},
		{"mixed text", equationBefore, strings.Replace(displayEquationParagraph, "<w:rPr/></w:r>", "<w:rPr/><w:t>Attached text</w:t></w:r>", 1), equationAfter},
		{"range", `<w:p><w:bookmarkStart w:id="1" w:name="ranged"/><w:r><w:t>Before</w:t></w:r></w:p>`, displayEquationParagraph, `<w:p><w:bookmarkEnd w:id="1"/><w:r><w:t>After</w:t></w:r></w:p>`},
		{"page break", `<w:p><w:r><w:t>Before</w:t><w:br w:type="page"/></w:r></w:p>`, displayEquationParagraph, equationAfter},
		{"column break", `<w:p><w:r><w:t>Before</w:t><w:br w:type="column"/></w:r></w:p>`, displayEquationParagraph, equationAfter},
		{"tracked paragraph", `<w:p><w:ins w:id="1"><w:r><w:t>Before</w:t></w:r></w:ins></w:p>`, displayEquationParagraph, equationAfter},
		{"section", `<w:p><w:pPr><w:sectPr/></w:pPr><w:r><w:t>Before</w:t></w:r></w:p>`, displayEquationParagraph, equationAfter},
		{"numbering", `<w:p><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Before</w:t></w:r></w:p>`, displayEquationParagraph, equationAfter},
		{"meaningful interstitial markup", equationBefore + "<!-- keep position -->", displayEquationParagraph, equationAfter},
	} {
		t.Run(test.name, func(t *testing.T) {
			session, path := withDocument(t, bodyXML(test.before+test.equation+test.after))
			original := fileBytes(t, path)
			start := mustSnapshot(t, session)
			run := displayEquationRun(start, 1)
			if run.Object == nil || run.Object.MoveDisplayMathUp {
				t.Fatalf("unexpected movement capability: %+v", run.Object)
			}
			if _, err := session.Apply(context.Background(), ApplyInput{SessionID: start.ID, BaseRevision: start.Revision,
				Operations: []Operation{equationMove(run.ID, "up")}}, "ai"); err == nil {
				t.Fatal("protected movement must fail")
			}
			if !bytes.Equal(original, fileBytes(t, path)) || mustSnapshot(t, session).Revision != start.Revision {
				t.Fatal("rejected movement changed persisted state")
			}
		})
	}
}

func TestWriterDisplayEquationMovesMustBeStandaloneAndUntracked(t *testing.T) {
	ctx := context.Background()
	t.Run("batch fields", func(t *testing.T) {
		session, path := withDocument(t, bodyXML(equationBefore+displayEquationParagraph+equationAfter))
		view := mustSnapshot(t, session)
		raw := fileBytes(t, path)
		id := displayEquationRun(view, 1).ID
		first, second := equationMove(id, "up"), equationMove(id, "down")
		second.Math.Expression = "unexpected"
		for _, operations := range [][]Operation{{first, first}, {second}} {
			if _, err := session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: operations}, "ai"); err == nil ||
				!bytes.Equal(raw, fileBytes(t, path)) {
				t.Fatal("invalid move batch was not rejected atomically")
			}
		}
	})
	t.Run("tracking enabled", func(t *testing.T) {
		_, path, _ := protectedTestDocument(t, `<w:trackRevisions/>`)
		rewritePackage(t, path, func(part string, data []byte) []byte {
			if part == "word/document.xml" {
				return []byte(bodyXML(equationBefore + displayEquationParagraph + equationAfter))
			}
			return data
		}, nil)
		session, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		view := mustSnapshot(t, session)
		raw := fileBytes(t, path)
		run := displayEquationRun(view, 1)
		if run.Object == nil || run.Object.MoveDisplayMathUp || run.Object.MoveDisplayMathDown {
			t.Fatalf("unexpected capabilities under tracking: %+v", run.Object)
		}
		if _, err := session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{equationMove(run.ID, "up")}}, "human"); err == nil ||
			!bytes.Equal(raw, fileBytes(t, path)) {
			t.Fatal("tracked document was moved without recording a revision")
		}
	})
}
