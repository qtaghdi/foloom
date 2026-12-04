package docx

import (
	"bytes"
	"context"
	"reflect"
	"testing"
)

func TestBasicProcessReorderPreservesStepAndConnectorIdentity(t *testing.T) {
	model := syntheticBasicProcess(t)
	original := model.process()
	for _, test := range []struct {
		from, to int
		want     []string
	}{
		{1, 0, []string{"two", "one", "three"}},
		{1, 2, []string{"one", "three", "two"}},
	} {
		data, drawing, err := original.reorder(test.from, test.to)
		if err != nil {
			t.Fatal(err)
		}
		next := *model
		next.data, err = parseSmartArtEditPart(data)
		if err != nil {
			t.Fatal(err)
		}
		next.drawing, err = parseSmartArtEditPart(drawing)
		if err != nil {
			t.Fatal(err)
		}
		if got := previewSmartArt(data).Items; !reflect.DeepEqual(got, test.want) {
			t.Fatalf("unexpected semantic order: %v", got)
		}
		edited := next.process()
		if edited == nil || len(edited.shapes) != len(original.shapes) {
			t.Fatal("stage movement damaged the native diagram")
		}
		for i, before := range original.steps {
			moved := edited.steps[i]
			source := i
			if i == test.from {
				source = test.to
			} else if i == test.to {
				source = test.from
			}
			if modelID(moved.logical) != modelID(original.steps[source].logical) ||
				modelID(moved.display) != modelID(original.steps[source].display) ||
				modelID(moved.parent) != modelID(before.parent) || modelID(moved.sibling) != modelID(before.sibling) ||
				modelID(moved.arrow) != modelID(before.arrow) || modelID(moved.arrowText) != modelID(before.arrowText) {
				t.Fatal("movements reassigned an unrelated position or lost stage identities")
			}
			oldShape, newShape := original.shapes[2*i], edited.shapes[2*i]
			if oldShape.geometry.x != newShape.geometry.x || oldShape.text.x != newShape.text.x ||
				modelID(newShape.shape) != modelID(original.shapes[2*source].shape) {
				t.Fatal("cached stage did not retain its identity in the new position")
			}
			if i < len(original.steps)-1 {
				oldArrow, newArrow := original.shapes[2*i+1].shape, edited.shapes[2*i+1].shape
				if !bytes.Equal(model.drawing.source[oldArrow.start:oldArrow.end], drawing[newArrow.start:newArrow.end]) {
					t.Fatal("cached arrow XML changed")
				}
			}
		}
		restoredData, _, err := edited.reorder(test.to, test.from)
		if err != nil || !reflect.DeepEqual(previewSmartArt(restoredData).Items, []string{"one", "two", "three"}) {
			t.Fatalf("inverse did not restore the original order: %v", err)
		}
	}
}

func TestBasicProcessStageReorderGuardsAndUndo(t *testing.T) {
	session, filename := createTest(t)
	ctx := context.Background()
	snap := mustSnapshot(t, session)
	apply := func(state Snapshot, edit Operation) (Snapshot, error) {
		return session.Apply(ctx, ApplyInput{SessionID: state.ID, BaseRevision: state.Revision, Operations: []Operation{edit}}, "ai")
	}
	created, err := apply(snap, Operation{Type: "insert_smartart", TargetID: snap.Blocks[0].ID, SmartArtInsert: &SmartArtInsert{Labels: []string{"Plan", "Build", "Review"}}})
	if err != nil {
		t.Fatal(err)
	}
	art := func(v Snapshot) Run {
		for _, run := range v.Blocks[0].Paragraph.Runs {
			if run.Object != nil && run.Object.Kind == "smartart" {
				return run
			}
		}
		t.Fatal("native SmartArt missing")
		return Run{}
	}
	run := art(created)
	if !run.Object.SmartArt.ProcessEdit.MoveStep {
		t.Fatal("reopened Basic Process did not advertise movement")
	}
	initial := fileBytes(t, filename)
	base := session.pkg
	for _, bad := range []SmartArtStructureEdit{
		{Action: "move_step", Step: 0, Destination: 1, ExpectedLast: "Review", ExpectedStep: "Build", ExpectedDestination: "Plan"},
		{Action: "move_step", Step: 1, Destination: 3, ExpectedLast: "Review", ExpectedStep: "Plan", ExpectedDestination: "Review"},
		{Action: "move_step", Step: 2, Destination: 1, ExpectedLast: "Review", ExpectedStep: "stale", ExpectedDestination: "Plan"},
		{Action: "move_step", Step: 2, Destination: 1, ExpectedLast: "Review", ExpectedStep: "Build", ExpectedDestination: "stale"},
		{Action: "delete_last", Step: 2, ExpectedLast: "Review"},
	} {
		_, err := apply(created, Operation{Type: "update_smartart_structure", TargetID: run.ID, SmartArtStructure: &bad})
		if err == nil || !bytes.Equal(fileBytes(t, filename), initial) {
			t.Fatalf("unsupported reorder changed file: %+v %v", bad, err)
		}
	}
	edit := Operation{Type: "update_smartart_structure", TargetID: run.ID, SmartArtStructure: &SmartArtStructureEdit{
		Action: "move_step", Step: 2, Destination: 1, ExpectedLast: "Review", ExpectedStep: "Build", ExpectedDestination: "Plan",
	}}
	moved, err := apply(created, edit)
	if err != nil || !reflect.DeepEqual(art(moved).Object.SmartArt.Items, []string{"Build", "Plan", "Review"}) {
		t.Fatalf("stage order not changed: %v", err)
	}
	after := fileBytes(t, filename)
	if _, err := apply(created, edit); err == nil || !bytes.Equal(fileBytes(t, filename), after) {
		t.Fatal("stale revision changed the file")
	}
	for _, part := range base.parts {
		name := part.header.Name
		if name != "word/diagrams/foloom-data.xml" && name != "word/diagrams/foloom-drawing.xml" &&
			!bytes.Equal(part.data, session.pkg.partData(name, nil)) {
			t.Fatalf("unrelated part changed: %s", name)
		}
	}
	historyRestore(t, session, "undo")
	if !bytes.Equal(fileBytes(t, filename), initial) {
		t.Fatal("history did not restore exact original")
	}
}
