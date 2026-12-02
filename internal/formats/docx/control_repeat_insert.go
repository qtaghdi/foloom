package docx

import (
	"fmt"
	"strings"
)

const repeatCompatibilityURI = "http://schemas.microsoft.com/office/word"
const repeatCompatibilitySetting = `<w:settings xmlns:w="` + wordNS + `"><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="` + repeatCompatibilityURI + `" w:val="15"/></w:compat></w:settings>`

type RepeatSectionInsert struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

func modernControlMode(settings *node, err error) string {
	if !allowControlEditsInSettings(settings, err) {
		return ""
	}
	// Foloom's minimal documents have no settings part. Create a modern
	// settings part when needed, without converting an imported settings file.
	if settings == nil {
		return "15"
	}
	if countChild(settings, "compat") != 1 {
		return ""
	}
	var mode *node
	for _, child := range settings.child("compat").children {
		if child.is("compatSetting") && child.attr("name") == "compatibilityMode" {
			if mode != nil {
				return ""
			}
			mode = child
		}
	}
	if mode == nil || len(mode.children) != 0 || strings.TrimSpace(mode.text.String()) != "" || mode.attr("uri") != repeatCompatibilityURI {
		return ""
	}
	return mode.attr("val")
}

func repeatInsertCompatible(settings *node, err error) bool {
	return modernControlMode(settings, err) == "15"
}

func validRepeatSectionInsert(input *RepeatSectionInsert) bool {
	if input == nil || len(input.Items) == 0 || len(input.Items) > maxRepeatItems ||
		len(input.Title) > 160 || !validText(input.Title) || strings.TrimSpace(input.Title) == "" {
		return false
	}
	for _, text := range input.Items {
		if len(text) > 1024 || !validText(text) || strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}

func (p *documentPackage) insertRepeatSection(t target, input *RepeatSectionInsert, changes map[string][]byte) (replacement, error) {
	if t.kind != "replace_paragraphs" || !t.bodyControlInsertable || !validRepeatSectionInsert(input) {
		return replacement{}, fmt.Errorf("DOCX repeating section requires an eligible body paragraph, a title and 1 to 32 plain text items")
	}
	_, _, settings, settingsErr := p.pageSettings(nil)
	if !repeatInsertCompatible(settings, settingsErr) {
		return replacement{}, fmt.Errorf("DOCX repeating sections require Word compatibility mode 15")
	}
	used, err := p.contentControlIDs()
	if err != nil {
		return replacement{}, err
	}
	var currentID int64
	nextID := func() int64 {
		currentID++
		for used[currentID] != 0 {
			currentID++
		}
		return currentID
	}
	paragraphs := usedParagraphIDs(t.paragraph.parent.parent)
	var xml strings.Builder
	title := escapeText(input.Title)
	fmt.Fprintf(&xml, `<frs:sdt xmlns:frs="%s" xmlns:frs15="%s" xmlns:frs14="%s" xmlns:frsmc="%s" frsmc:Ignorable="frs15 frs14"><frs:sdtPr><frs:alias frs:val="%s"/><frs:id frs:val="%d"/><frs15:repeatingSection><frs15:sectionTitle frs15:val="%s"/></frs15:repeatingSection></frs:sdtPr><frs:sdtContent>`,
		wordNS, wordRepeatNS, word2010NS, markupCompatNS, title, nextID(), title)
	for _, text := range input.Items {
		paragraphID, err := paragraphs.reserve()
		if err != nil {
			return replacement{}, err
		}
		fmt.Fprintf(&xml, `<frs:sdt><frs:sdtPr><frs:id frs:val="%d"/><frs15:repeatingSectionItem/></frs:sdtPr><frs:sdtContent><frs:p frs14:paraId="%s"><frs:r><frs:t xml:space="preserve">%s</frs:t></frs:r></frs:p></frs:sdtContent></frs:sdt>`,
			nextID(), paragraphID, escapeText(text))
	}
	xml.WriteString(`</frs:sdtContent></frs:sdt>`)
	if settings == nil {
		filename, err := p.addWordPart(changes, "settings", "rIdRepeatSettings")
		if err != nil {
			return replacement{}, err
		}
		changes[filename] = []byte(repeatCompatibilitySetting)
	}
	return replacement{start: t.paragraph.end, end: t.paragraph.end, data: []byte(xml.String())}, nil
}
