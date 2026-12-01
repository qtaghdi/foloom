package docx

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

const testSettingsPath = "word/options.xml"

func protectedTestDocument(t *testing.T, restriction string) (*Session, string, []byte) {
	t.Helper()
	_, filename := createTest(t)
	settings := []byte(`<w:settings xmlns:w="` + wordNS + `">` + restriction + `</w:settings>`)
	relations := []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="options" Type="` + officeRelNS + `/settings" Target="options.xml"/></Relationships>`)
	rewritePackage(t, filename, func(_ string, data []byte) []byte { return data }, map[string][]byte{
		documentRelationships: relations,
		testSettingsPath:      settings,
	})
	session, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	return session, filename, settings
}

func TestDocumentProtectionStopsUnauthorizedWrites(t *testing.T) {
	for _, test := range []struct {
		name, setting string
		mode          Protection
	}{
		{"read only", `<w:documentProtection w:enforcement="true" w:edit="readOnly"/>`, ProtectionReadOnly},
		{"omitted enforcement", `<w:documentProtection w:edit="readOnly"/>`, ProtectionReadOnly},
		{"ambiguous enforcement", `<w:documentProtection w:enforcement="bad" w:edit="comments"/>`, ProtectionReadOnly},
		{"duplicate", `<w:documentProtection w:enforcement="false" w:edit="readOnly"/><w:documentProtection w:edit="trackedChanges"/>`, ProtectionReadOnly},
		{"write protection", `<w:writeProtection w:recommended="1"/>`, ProtectionReadOnly},
		{"formatting restriction", `<w:documentProtection w:edit="none" w:formatting="1" w:enforcement="1"/>`, ProtectionReadOnly},
		{"comments", `<w:documentProtection w:enforcement="1" w:edit="comments"/>`, ProtectionComments},
		{"tracked changes", `<w:documentProtection w:enforcement="on" w:edit="trackedChanges"/>`, ProtectionTrackedChanges},
		{"forms", `<w:documentProtection w:enforcement="true" w:edit="forms"/>`, ProtectionForms},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			session, filename, _ := protectedTestDocument(t, test.setting)
			before := mustSnapshot(t, session)
			if before.Protection != test.mode {
				t.Fatalf("protection = %q, want %q", before.Protection, test.mode)
			}
			raw := fileBytes(t, filename)
			input := batch(before, "replace_run_text", before.Blocks[0].Paragraph.Runs[0], "replacement")
			if test.mode == ProtectionComments {
				input.Operations = append([]Operation{{Type: "add_comment", TargetID: before.Blocks[0].ID, Comment: &CommentEdit{Text: "Allowed comment"}}}, input.Operations...)
			}
			if _, err := session.Apply(ctx, input, "human"); !errors.Is(err, ErrDocumentProtected) {
				t.Fatalf("human apply error = %v", err)
			}
			if _, err := session.Apply(ctx, input, "ai"); !errors.Is(err, ErrDocumentProtected) {
				t.Fatalf("AI apply error = %v", err)
			}
			if _, err := session.RecoveryFile(ctx, input); !errors.Is(err, ErrDocumentProtected) {
				t.Fatalf("copy with invalid draft error = %v", err)
			}
			input.Operations = nil
			if copy, err := session.RecoveryFile(ctx, input); err != nil || !bytes.Equal(copy, raw) {
				t.Fatalf("original-byte copy error = %v", err)
			}
			after := mustSnapshot(t, session)
			if after.Revision != before.Revision || after.History != before.History || after.Sequence != before.Sequence || !bytes.Equal(fileBytes(t, filename), raw) {
				t.Fatal("a rejected edit affected revision, history, sequence, or bytes")
			}
		})
	}
}

func TestDocumentProtectionPermitsExplicitReviewOperations(t *testing.T) {
	for _, test := range []struct {
		setting string
		kind    string
	}{
		{`<w:documentProtection w:edit="readOnly" w:enforcement="off"/>`, "replace_run_text"},
		{`<w:documentProtection w:edit="none" w:enforcement="1"/>`, "replace_run_text"},
		{`<w:documentProtection w:edit="comments" w:enforcement="1"/>`, "add_comment"},
		{`<w:documentProtection w:edit="trackedChanges" w:enforcement="1"/>`, "track_run_text"},
	} {
		t.Run(test.kind+test.setting, func(t *testing.T) {
			ctx := context.Background()
			session, filename, settings := protectedTestDocument(t, test.setting)
			before := mustSnapshot(t, session)
			input := batch(before, test.kind, before.Blocks[0].Paragraph.Runs[0], "replacement")
			if test.kind == "add_comment" {
				input.Operations[0] = Operation{Type: test.kind, TargetID: before.Blocks[0].ID, Comment: &CommentEdit{Text: "Allowed comment"}}
			}
			after, err := session.Apply(ctx, input, "human")
			if err != nil || after.Revision != before.Revision+1 || after.Protection != before.Protection {
				t.Fatalf("allowed edit revision = %d, protection = %q, error = %v", after.Revision, after.Protection, err)
			}
			switch test.kind {
			case "add_comment":
				if len(after.Comments) != 1 || after.Blocks[0].Paragraph.Runs[0].Text != "hello" {
					t.Fatal("comments-only edit did not preserve the body")
				}
			case "track_run_text":
				if !after.TrackedChanges {
					t.Fatal("tracked edit missing")
				}
			}
			if after.Protection != "" {
				input := HistoryInput{SessionID: after.ID, BaseRevision: after.Revision, Direction: "undo"}
				if _, err := session.RestoreHistory(ctx, input, "ai"); !errors.Is(err, ErrDocumentProtected) {
					t.Fatalf("protected history restore error = %v", err)
				}
			}
			reopened, err := Open(ctx, filename)
			if err != nil {
				t.Fatal(err)
			}
			disk := mustSnapshot(t, reopened)
			if disk.Protection != after.Protection || disk.Revision != after.Revision || !bytes.Equal(reopened.pkg.partData(testSettingsPath, nil), settings) {
				t.Fatal("original protection XML or accepted revision changed")
			}
		})
	}
}
