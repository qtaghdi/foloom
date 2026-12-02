package docx

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestInsertNativeSmartArtReopensAndUndoes(t *testing.T) {
	ctx := context.Background()
	filename := filepath.Join(t.TempDir(), "new process.docx")
	session, err := Create(ctx, filename, []InitialBlock{{Type: "paragraph"}})
	if err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, filename)
	original := mustSnapshot(t, session)
	labels := []string{"Design", "Build & verify", "Ship"}
	created, err := session.Apply(ctx, ApplyInput{SessionID: original.ID, BaseRevision: original.Revision,
		Operations: []Operation{{Type: "insert_smartart", TargetID: original.Blocks[0].ID, SmartArtInsert: &SmartArtInsert{Labels: labels}}},
	}, "human")
	if err != nil {
		t.Fatal(err)
	}
	runs := created.Blocks[0].Paragraph.Runs
	run := runs[len(runs)-1]
	if run.Object == nil || run.Object.SmartArt == nil || run.Object.SmartArt.ProcessEdit == nil ||
		!run.Object.SmartArt.ProcessEdit.Append || !run.Object.SmartArt.ProcessEdit.DeleteLast ||
		!slices.Equal(run.Object.SmartArt.Items, labels) {
		t.Fatalf("expected native, editable Basic Process, got %#v", run.Object)
	}
	edited, err := session.Apply(ctx, ApplyInput{SessionID: created.ID, BaseRevision: created.Revision,
		Operations: []Operation{{Type: "update_smartart_structure", TargetID: run.ID, SmartArtStructure: &SmartArtStructureEdit{Action: "append", ExpectedLast: "Ship", Label: "Review"}}},
	}, "human")
	if err != nil || !slices.Equal(edited.Blocks[0].Paragraph.Runs[len(runs)-1].Object.SmartArt.Items, append(labels, "Review")) {
		t.Fatalf("native new process could not be extended: %v", err)
	}
	reopened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	opened := mustSnapshot(t, reopened)
	if !slices.Equal(opened.Blocks[0].Paragraph.Runs[len(runs)-1].Object.SmartArt.Items, append(labels, "Review")) {
		t.Fatal("new process labels changed when reopening the saved file")
	}
	historyRestore(t, reopened, "undo")
	historyRestore(t, reopened, "undo")
	if !bytes.Equal(fileBytes(t, filename), before) {
		t.Fatal("could not restore exact package before native object authoring")
	}
}

func TestInsertNativeSmartArtPreservesSettingsAndValidatesStepLimits(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		mode   string
		labels []string
		allow  bool
	}{
		{name: "modern settings", mode: "15", labels: []string{"one", "two"}, allow: true},
		{name: "legacy settings", mode: "14", labels: []string{"one", "two"}},
		{name: "unspecified settings mode", mode: "unspecified", labels: []string{"one", "two"}},
		{name: "one label", labels: []string{"one"}},
		{name: "long label", labels: []string{"one", strings.Repeat("a", 49)}},
		{name: "maximum", labels: []string{strings.Repeat("a", 48), "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}, allow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, filename := withDocument(t, bodyXML(`<w:p><w:r><w:t>Keep</w:t></w:r></w:p>`))
			var settings string
			if tc.mode != "" {
				settings = strings.Replace(repeatCompatibilitySetting, `w:val="15"`, `w:val="`+tc.mode+`"`, 1)
				if tc.mode == "unspecified" {
					settings = `<w:settings xmlns:w="` + wordNS + `"/>`
				}
				rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
					"word/imported-settings.xml": []byte(settings),
					documentRelationships:        []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="settings" Type="` + officeRelNS + `/settings" Target="imported-settings.xml"/></Relationships>`),
				})
				var err error
				session, err = Open(ctx, filename)
				if err != nil {
					t.Fatal(err)
				}
			}
			before := fileBytes(t, filename)
			original := mustSnapshot(t, session)
			if original.Blocks[0].Paragraph.SmartArtInsertable != (tc.mode == "" || tc.mode == "15") {
				t.Fatal("insertion capability did not match package settings")
			}
			after, err := session.Apply(ctx, ApplyInput{SessionID: original.ID, BaseRevision: original.Revision, Operations: []Operation{{
				Type: "insert_smartart", TargetID: original.Blocks[0].ID, SmartArtInsert: &SmartArtInsert{Labels: tc.labels},
			}}}, "ai")
			if !tc.allow {
				if err == nil || !bytes.Equal(before, fileBytes(t, filename)) || mustSnapshot(t, session).Revision != original.Revision {
					t.Fatal("rejected insertion changed document or revision")
				}
				return
			}
			if err != nil || !slices.Equal(after.Blocks[0].Paragraph.Runs[1].Object.SmartArt.Items, tc.labels) {
				t.Fatalf("valid boundary rejected: %v", err)
			}
			if settings != "" && string(session.pkg.partData("word/imported-settings.xml", nil)) != settings {
				t.Fatal("insertion changed original settings")
			}
		})
	}
}

func TestAuthoredSmartArtGrowthKeepsFrameAndFitsCachedLabels(t *testing.T) {
	ctx := context.Background()
	session, _ := withDocument(t, bodyXML(`<w:p><w:r><w:t>Keep</w:t></w:r></w:p>`))
	view := mustSnapshot(t, session)
	view, err := session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
		Type: "insert_smartart", TargetID: view.Blocks[0].ID,
		SmartArtInsert: &SmartArtInsert{Labels: []string{strings.Repeat("W", maxProcessStepBytes), "two"}},
	}}}, "human")
	if err != nil {
		t.Fatal(err)
	}
	frame := bytes.Clone(session.pkg.document)
	resize := func(action, label string) {
		t.Helper()
		run := view.Blocks[0].Paragraph.Runs[1]
		last := run.Object.SmartArt.Items[len(run.Object.SmartArt.Items)-1]
		var err error
		view, err = session.Apply(ctx, ApplyInput{SessionID: view.ID, BaseRevision: view.Revision, Operations: []Operation{{
			Type: "update_smartart_structure", TargetID: run.ID,
			SmartArtStructure: &SmartArtStructureEdit{Action: action, ExpectedLast: last, Label: label},
		}}}, "human")
		if err != nil || !bytes.Equal(session.pkg.document, frame) {
			t.Fatalf("authored structure changed its frame or failed: %v", err)
		}
	}
	for i := minProcessSteps; i < maxProcessSteps; i++ {
		resize("append", strconv.Itoa(i+1))
	}
	run := view.Blocks[0].Paragraph.Runs[1]
	changed := run.Object.SmartArt
	if len(changed.Items) != maxProcessSteps || changed.LabelLimit != maxProcessStepBytes || changed.ProcessEdit.Append || !changed.ProcessEdit.DeleteLast {
		t.Fatal("resized native authoring limits were not projected")
	}
	labelPart := session.pkg.partData("word/diagrams/foloom-drawing.xml", nil)
	if !bytes.Contains(labelPart, []byte(`sz="550"`)) || bytes.Contains(labelPart, []byte(`sz="1100"`)) {
		t.Fatal("growing the process did not reduce cached font sizes to fit the boxes")
	}
	resize("delete_last", "")
	if len(view.Blocks[0].Paragraph.Runs[1].Object.SmartArt.Items) != maxProcessSteps-1 {
		t.Fatal("native authored deletion failed")
	}
}
