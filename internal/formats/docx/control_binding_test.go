package docx

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

const boundStoreID = "{6273AD83-1131-4A94-A12D-8180492E12E9}"
const boundDataPart = "customXml/item1.xml"
const boundPropsPart = "customXml/itemProps1.xml"
const boundData = `<x:form xmlns:x="urn:example:order"><x:value>Old &amp; new</x:value><x:keep flag="1">separate</x:keep></x:form>`
const boundText = `<w:sdt><w:sdtPr><w:id w:val="-185"/><w:alias w:val="Order" /><w:dataBinding w:prefixMappings="xmlns:ns0='urn:example:order'" w:xpath="/ns0:form[1]/ns0:value[1]" w:storeItemID="` + boundStoreID + `"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:rPr><w:b/></w:rPr><w:t>Old &amp; new</w:t></w:r></w:sdtContent></w:sdt>`

func boundTextFixture(t *testing.T, body, data string, others map[string][]byte) (*Session, string) {
	t.Helper()
	_, filename := createTest(t)
	props := `<ds:datastoreItem xmlns:ds="` + customXMLStoreNS + `" ds:itemID="` + boundStoreID + `"><ds:schemaRefs/></ds:datastoreItem>`
	parts := map[string][]byte{
		boundDataPart:                    []byte(data),
		boundPropsPart:                   []byte(props),
		documentRelationships:            []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rBoundStore" Type="` + officeRelNS + `/customXml" Target="../customXml/item1.xml"/></Relationships>`),
		"customXml/_rels/item1.xml.rels": []byte(`<Relationships xmlns="` + packageRelNS + `"><Relationship Id="rProps" Target="itemProps1.xml" Type="` + officeRelNS + `/customXmlProps"/></Relationships>`),
	}
	for name, value := range others {
		parts[name] = value
	}
	rewritePackage(t, filename, func(name string, data []byte) []byte {
		switch name {
		case "word/document.xml":
			return []byte(bodyXML(body))
		case "[Content_Types].xml":
			return bytes.Replace(data, []byte("</Types>"), []byte(`<Override PartName="/customXml/itemProps1.xml" ContentType="`+customXMLPropertiesType+`"/></Types>`), 1)
		default:
			return data
		}
	}, parts)
	opened, err := Open(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	return opened, filename
}

func TestBoundControlTextUpdatesOnlyItsMatchingXMLLeaf(t *testing.T) {
	ctx := context.Background()
	s, filename := boundTextFixture(t, "<w:p>"+boundText+"</w:p><w:p><w:r><w:t>unrelated</w:t></w:r></w:p>", boundData, nil)
	original := fileBytes(t, filename)
	beforePackage := s.pkg
	before := mustSnapshot(t, s)
	run := before.Blocks[0].Paragraph.Runs[0]
	if !run.Object.Editable || !run.Object.BoundControl || run.Object.UnwrapEditable || run.Object.Text != "Old & new" {
		t.Fatalf("bound control preview mismatch: %+v", run.Object)
	}
	newValue := " 새 팀 <&> "
	input := batch(before, "update_control_text", run, newValue)
	if _, err := s.Apply(ctx, batch(before, "unwrap_control", run, newValue), "human"); err == nil {
		t.Fatal("bound control was unwrapped")
	}
	badBatch := input
	badBatch.Operations = append(append([]Operation(nil), input.Operations...), Operation{Type: "update_control_text", TargetID: "absent"})
	if _, err := s.Apply(ctx, badBatch, "human"); err == nil || !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("partial batch changed the file")
	}
	staleValue := batch(before, "update_control_text", run, newValue)
	staleValue.Operations[0].ExpectedText = "different"
	if _, err := s.Apply(ctx, staleValue, "ai"); err == nil {
		t.Fatal("stale value was accepted")
	}
	saved, err := s.Apply(ctx, input, "human")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != before.Revision+1 || saved.Blocks[0].Paragraph.Runs[0].Object.Text != newValue {
		t.Fatalf("unexpected saved control: %+v", saved.Blocks[0].Paragraph.Runs[0])
	}
	if _, err := s.Apply(ctx, input, "human"); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision was not rejected: %v", err)
	}
	for _, part := range beforePackage.parts {
		name := part.header.Name
		actual := s.pkg.partData(name, nil)
		switch name {
		case "word/document.xml":
			if !bytes.Contains(actual, []byte(`w:val="-185"`)) || !bytes.Contains(actual, []byte(`<w:rPr><w:b/></w:rPr>`)) {
				t.Fatal("native ID or formatting changed")
			}
		case boundDataPart:
			if string(actual) != strings.Replace(boundData, "Old &amp; new", escapeText(newValue), 1) {
				t.Fatal("store edit changed content outside the leaf")
			}
		default:
			if !bytes.Equal(actual, part.data) {
				t.Fatalf("unrelated OOXML part changed: %s", name)
			}
		}
	}
	opened, err := Open(ctx, filename)
	if err != nil {
		t.Fatal(err)
	}
	object := mustSnapshot(t, opened).Blocks[0].Paragraph.Runs[0].Object
	if !object.BoundControl || !object.Editable || object.Text != newValue {
		t.Fatalf("reopened control mismatch: %+v", object)
	}
	historyRestore(t, opened, "undo")
	if !bytes.Equal(original, fileBytes(t, filename)) {
		t.Fatal("undo did not restore exact original bytes")
	}
}

func TestBoundControlTextDeniesAmbiguousOrProtectedMappings(t *testing.T) {
	for _, test := range []struct {
		name, control, data, other string
	}{
		{"cached value mismatch", boundText, strings.Replace(boundData, "Old", "External", 1), ""},
		{"duplicate leaf", boundText, strings.Replace(boundData, "</x:form>", "<x:value>also</x:value></x:form>", 1), ""},
		{"shared store", boundText, boundData, strings.Replace(boundText, "-185", "77", 1)},
		{"duplicate ID", boundText, boundData, `<w:sdt><w:sdtPr><w:id w:val="-185"/><w:text/></w:sdtPr><w:sdtContent><w:r><w:t>separate</w:t></w:r></w:sdtContent></w:sdt>`},
		{"locked", strings.Replace(boundText, "<w:text/>", `<w:text/><w:lock w:val="contentLocked"/>`, 1), boundData, ""},
		{"descendant XPath", strings.Replace(boundText, "/ns0:form[1]/ns0:value[1]", "//ns0:value", 1), boundData, ""},
		{"lexical CDATA", boundText, strings.Replace(boundData, "Old &amp; new", "<![CDATA[Old & new]]>", 1), ""},
		{"reference boundary", `<w:bookmarkStart w:id="11" w:name="ref"/>` + boundText + `<w:bookmarkEnd w:id="11"/>`, boundData, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, filename := boundTextFixture(t, "<w:p>"+test.control+"</w:p><w:p>"+test.other+"</w:p>", test.data, nil)
			before := mustSnapshot(t, s)
			run := before.Blocks[0].Paragraph.Runs[0]
			initial := fileBytes(t, filename)
			if run.Object.Editable || run.Object.BoundControl || run.Object.UnwrapEditable {
				t.Fatalf("protected control was exposed: %+v", run.Object)
			}
			if _, err := s.Apply(context.Background(), batch(before, "update_control_text", run, "new"), "human"); err == nil ||
				!bytes.Equal(initial, fileBytes(t, filename)) || mustSnapshot(t, s).Revision != before.Revision {
				t.Fatal("protected control changed")
			}
		})
	}
}
