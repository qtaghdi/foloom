package pptx

import (
	"encoding/xml"
	"fmt"
	"sort"
	"unicode/utf8"
)

const (
	maxMasterTexts      = 24
	maxMasterTextLength = 256
)

type MasterText struct {
	Master int    `json:"master"`
	ID     uint32 `json:"id"`
	Name   string `json:"name,omitempty"`
	Text   string `json:"text"`
}

type MasterTextChange struct {
	Master       int    `json:"master" jsonschema:"Registered master ID from masterTexts at the current revision"`
	ID           uint32 `json:"id" jsonschema:"Ordinary text box ID from the same master"`
	ExpectedText string `json:"expectedText" jsonschema:"Exact saved text from the identified master text box"`
	Text         string `json:"text" jsonschema:"New plain text of up to 256 characters"`
}

type masterTextRecord struct {
	value MasterText
	run   textRun
}

var masterObjectTreePath = [...]xml.Name{
	{Space: presentationNS, Local: "sldMaster"},
	{Space: presentationNS, Local: "cSld"},
	{Space: presentationNS, Local: "spTree"},
}

func masterTextFormatting(path []xml.Name) bool {
	return samePath(path, presentationNS, "txBody", drawingNS, "p", drawingNS, "pPr") ||
		samePath(path, presentationNS, "txBody", drawingNS, "p", drawingNS, "endParaRPr") ||
		samePath(path, presentationNS, "txBody", drawingNS, "bodyPr", drawingNS, "spAutoFit") ||
		samePath(path, presentationNS, "txBody", drawingNS, "bodyPr", drawingNS, "normAutofit") ||
		samePath(path, presentationNS, "txBody", drawingNS, "bodyPr", drawingNS, "noAutofit")
}

func validMasterText(text string) bool {
	return validText(text) && utf8.RuneCountInString(text) <= maxMasterTextLength
}

func readMasterTexts(raw []byte, master int) []masterTextRecord {
	objects, err := scanCanvasObjects(raw, masterObjectTreePath)
	if err != nil || len(objects) == 0 {
		return nil
	}
	tree, err := inspectCanvasAuthoring(raw, masterObjectTreePath)
	if err != nil || tree.insert < 0 {
		return nil
	}
	runs, err := scanCanvasText(raw, "sldMaster")
	if err != nil || len(runs) == 0 {
		return nil
	}
	byID := make(map[uint32]objectPart, len(objects))
	for _, object := range objects {
		byID[object.ID] = object
	}
	var eligible []masterTextRecord
	for _, member := range tree.members {
		object, found := byID[member.id]
		if !found || member.kind() != "textBox" {
			continue
		}
		index := sort.Search(len(runs), func(i int) bool { return runs[i].start >= member.span.start })
		if index == len(runs) || runs[index].end > member.span.end || !validMasterText(runs[index].text) ||
			index+1 < len(runs) && runs[index+1].start < member.span.end {
			continue
		}
		name := object.Name
		if len(name) > 192 || !validText(name) {
			name = ""
		}
		eligible = append(eligible, masterTextRecord{
			value: MasterText{Master: master, ID: member.id, Name: name, Text: runs[index].text},
			run:   runs[index],
		})
		if len(eligible) == maxMasterTexts {
			break
		}
	}
	return eligible
}

func applyMasterText(data []byte, update MasterTextChange) ([]byte, error) {
	if update.Master < 1 || update.ID < 1 || !validMasterText(update.ExpectedText) || !validMasterText(update.Text) {
		return nil, fmt.Errorf("마스터 텍스트 상자와 새 문구를 확인하세요")
	}
	_, _, metadata, err := readPackage(data)
	if err != nil {
		return nil, err
	}
	if metadata.signed {
		return nil, fmt.Errorf("서명된 PPTX의 마스터는 읽기 전용입니다")
	}
	for _, layout := range metadata.layouts {
		if layout.Master != update.Master {
			continue
		}
		for _, record := range layout.masterTexts {
			if record.value.ID != update.ID {
				continue
			}
			if record.value.Text != update.ExpectedText {
				return nil, fmt.Errorf("현재 마스터 텍스트를 다시 확인하세요")
			}
			if record.value.Text == update.Text {
				return nil, nil
			}
			run := record.run
			run.text = update.Text
			return rewrite(data, map[string][]textRun{layout.masterPart: {run}})
		}
		break
	}
	return nil, fmt.Errorf("등록된 마스터에서 수정할 기존 텍스트 상자를 찾을 수 없습니다")
}
