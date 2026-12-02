package docx

import (
	"fmt"
	"strings"
)

const (
	checkboxCheckedGlyph   = "☒"
	checkboxUncheckedGlyph = "☐"
)

type CheckboxEdit struct {
	Checked  *bool  `json:"checked"`
	Expected *bool  `json:"expected,omitempty"`
	Label    string `json:"label,omitempty"`
}

type checkboxControl struct {
	property, state, glyph *node
	checked                bool
}

func checkboxControlNodes(control *node, data []byte) *checkboxControl {
	if !control.is("sdt") || countChild(control, "sdtPr") != 1 || countChild(control, "sdtContent") != 1 ||
		countChild(control, "sdtEndPr") > 1 || len(control.children) != 2+countChild(control, "sdtEndPr") ||
		strings.TrimSpace(control.text.String()) != "" || strings.Contains(string(data[control.start:control.end]), "<!--") {
		return nil
	}
	props, content := control.child("sdtPr"), control.child("sdtContent")
	if strings.TrimSpace(props.text.String()) != "" || strings.TrimSpace(content.text.String()) != "" || !allowsControlValueEdit(props) {
		return nil
	}
	var property *node
	for _, item := range props.children {
		switch {
		case item.name.Space == word2010NS && item.name.Local == "checkbox" && property == nil:
			property = item
		case item.is("alias"), item.is("tag"), item.is("id"), item.is("rPr"), item.is("lock"), item.is("placeholder"):
		case controlPresentationProperty(item):
		default:
			return nil
		}
	}
	if property == nil || !onlyNamespaceAttributes(property) || strings.TrimSpace(property.text.String()) != "" {
		return nil
	}
	check := &checkboxControl{property: property}
	lastOrder := 0
	for _, part := range property.children {
		if part.name.Space != word2010NS || len(part.children) != 0 || strings.TrimSpace(part.text.String()) != "" {
			return nil
		}
		order := 0
		for _, attr := range part.attrs {
			if !isNamespaceAttribute(attr) && (attr.Name.Space != word2010NS || (attr.Name.Local != "val" &&
				(attr.Name.Local != "font" || part.name.Local == "checked"))) {
				return nil
			}
		}
		value := attribute(part, word2010NS, "val")
		switch part.name.Local {
		case "checked":
			order = 1
			check.state = part
			switch value {
			case "", "1", "true", "on":
				check.checked = true
			case "0", "false", "off":
			default:
				return nil
			}
		case "checkedState":
			order = 2
			if value != "" && value != "2612" {
				return nil
			}
		case "uncheckedState":
			order = 3
			if value != "" && value != "2610" {
				return nil
			}
		default:
			return nil
		}
		font := attribute(part, word2010NS, "font")
		if order <= lastOrder || font != "" && !strings.EqualFold(font, "MS Gothic") {
			return nil
		}
		lastOrder = order
	}
	texts, cached := plainTextRunNodes(content.children)
	if len(texts) != 1 || cached != checkboxGlyph(check.checked) {
		return nil
	}
	check.glyph = texts[0]
	return check
}

func checkboxGlyph(checked bool) string {
	if checked {
		return checkboxCheckedGlyph
	}
	return checkboxUncheckedGlyph
}

func checkboxStateXML(checked bool) string {
	value := "0"
	if checked {
		value = "1"
	}
	return `<fcb14:checked xmlns:fcb14="` + word2010NS + `" fcb14:val="` + value + `"/>`
}

func (p *documentPackage) insertCheckbox(t target, input *CheckboxEdit, changes map[string][]byte) (replacement, error) {
	if t.kind != "replace_paragraphs" || !t.bodyControlInsertable || input == nil || input.Checked == nil || input.Expected != nil ||
		len(input.Label) > 160 || !validText(input.Label) {
		return replacement{}, fmt.Errorf("invalid DOCX checkbox insertion")
	}
	_, _, settings, err := p.pageSettings(nil)
	mode := modernControlMode(settings, err)
	if mode != "14" && mode != "15" {
		return replacement{}, fmt.Errorf("DOCX checkbox requires Word compatibility mode 14 or 15")
	}
	used, err := p.contentControlIDs()
	if err != nil {
		return replacement{}, err
	}
	id := int64(1)
	for used[id] != 0 {
		id++
	}
	if settings == nil {
		part, err := p.addWordPart(changes, "settings", "rIdCheckboxSettings")
		if err != nil {
			return replacement{}, err
		}
		changes[part] = []byte(repeatCompatibilitySetting)
	}
	alias := ""
	if strings.TrimSpace(input.Label) != "" {
		alias = `<fcb:alias fcb:val="` + escapeText(input.Label) + `"/>`
	}
	markup := fmt.Sprintf(`<fcb:sdt xmlns:fcb="%s" xmlns:fcb14="%s" xmlns:fcbmc="%s" fcbmc:Ignorable="fcb14"><fcb:sdtPr>%s<fcb:id fcb:val="%d"/><fcb14:checkbox>%s<fcb14:checkedState fcb14:val="2612" fcb14:font="MS Gothic"/><fcb14:uncheckedState fcb14:val="2610" fcb14:font="MS Gothic"/></fcb14:checkbox></fcb:sdtPr><fcb:sdtContent><fcb:r><fcb:t>%s</fcb:t></fcb:r></fcb:sdtContent></fcb:sdt>`,
		wordNS, word2010NS, markupCompatNS, alias, id, checkboxStateXML(*input.Checked), checkboxGlyph(*input.Checked))
	return appendParagraphContent(p.document, t.paragraph, markup), nil
}

func (p *documentPackage) updateCheckbox(t target, input *CheckboxEdit) ([]replacement, error) {
	if t.kind != "update_control_checkbox" || input == nil || input.Checked == nil || input.Expected == nil ||
		input.Label != "" || *input.Checked == *input.Expected {
		return nil, fmt.Errorf("invalid DOCX checkbox state change")
	}
	_, _, settings, err := p.pageSettings(nil)
	ranges, valid := contentControlRanges(t.paragraph.parent)
	if !allowControlEditsInSettings(settings, err) || !valid || ranges[t.paragraph] {
		return nil, fmt.Errorf("protected DOCX checkbox")
	}
	check := checkboxControlNodes(t.node, p.document)
	if check == nil || check.checked != *input.Expected {
		return nil, fmt.Errorf("stale or unsupported DOCX checkbox state")
	}
	// A validated glyph is one known Unicode character in an existing text
	// element. Its opening tag and whitespace policy do not need changing.
	glyph := replacement{check.glyph.inner, check.glyph.endStart, []byte(checkboxGlyph(*input.Checked))}
	state := checkboxStateXML(*input.Checked)
	if check.state != nil {
		return []replacement{{check.state.start, check.state.end, []byte(state)}, glyph}, nil
	}
	mark := check.property
	if mark.inner == mark.end {
		open, close := scopedOpening(mark, p.document, false)
		return []replacement{{mark.start, mark.end, []byte(open + state + close)}, glyph}, nil
	}
	return []replacement{{mark.inner, mark.inner, []byte(state)}, glyph}, nil
}
