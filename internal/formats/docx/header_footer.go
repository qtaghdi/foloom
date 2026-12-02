package docx

import (
	"encoding/xml"
	"fmt"
	"path"
	"strings"
)

const officeRelNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"

type HeaderFooterUpdate struct {
	Kind               string  `json:"kind"`
	Variant            string  `json:"variant"`
	LinkPrevious       bool    `json:"linkPrevious,omitempty"`
	Text               *string `json:"text,omitempty"`
	PageNumber         *bool   `json:"pageNumber,omitempty"`
	TotalPages         *bool   `json:"totalPages,omitempty"`
	CompactPageNumbers *bool   `json:"compactPageNumbers,omitempty" jsonschema:"Place PAGE and NUMPAGES together as PAGE / NUMPAGES. Both fields must be enabled"`
}
type HeaderFooterInfo struct {
	Truncated          bool   `json:"truncated,omitempty"`
	Kind               string `json:"kind"`
	Variant            string `json:"variant"`
	Linked             bool   `json:"linked"`
	SourceSectionID    string `json:"sourceSectionId,omitempty"`
	Text               string `json:"text"`
	Editable           bool   `json:"editable"`
	PageNumber         bool   `json:"pageNumber,omitempty"`
	TotalPages         bool   `json:"totalPages,omitempty"`
	CompactPageNumbers bool   `json:"compactPageNumbers,omitempty"`
}

func attribute(n *node, namespace, name string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.attrs {
		if a.Name.Space == namespace && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (p *documentPackage) relatedPart(id, kind string, changes map[string][]byte) string {
	data := p.partData("word/_rels/document.xml.rels", changes)
	if len(data) == 0 {
		return ""
	}
	root, err := parseXML(data)
	if err != nil {
		return ""
	}
	for _, child := range root.children {
		if attribute(child, "", "Id") != id || attribute(child, "", "Type") != officeRelNS+"/"+kind || attribute(child, "", "TargetMode") == "External" {
			continue
		}
		target := attribute(child, "", "Target")
		if strings.HasPrefix(target, "/") {
			return strings.TrimPrefix(path.Clean(target), "/")
		}
		return path.Clean(path.Join("word", target))
	}
	return ""
}
func (p *documentPackage) relationshipID(filename string, changes map[string][]byte) string {
	root, err := parseXML(p.partData("word/_rels/document.xml.rels", changes))
	if err != nil {
		return ""
	}
	for _, child := range root.children {
		kind := strings.TrimPrefix(attribute(child, "", "Type"), officeRelNS+"/")
		if kind != "header" && kind != "footer" && kind != "settings" || attribute(child, "", "TargetMode") == "External" {
			continue
		}
		target := attribute(child, "", "Target")
		if strings.HasPrefix(target, "/") {
			target = strings.TrimPrefix(path.Clean(target), "/")
		} else {
			target = path.Clean(path.Join("word", target))
		}
		if target == filename {
			return attribute(child, "", "Id")
		}
	}

	return ""
}

func headerReference(props *node, kind, variant string) (*node, error) {
	var found *node
	if props == nil {
		return nil, nil
	}
	for _, child := range props.children {
		if child.is(kind+"Reference") && child.attr("type") == variant {
			if found != nil {
				return nil, fmt.Errorf("duplicate DOCX header/footer reference")
			}
			found = child
		}
	}
	return found, nil
}

type headerFooterContent struct {
	text               string
	editable           bool
	pageNumber         bool
	totalPages         bool
	compactPageNumbers bool
}

func plainHeader(data []byte, kind string) headerFooterContent {
	root, err := parseXML(data)
	tag := "hdr"
	if kind == "footer" {
		tag = "ftr"
	}
	if err != nil || !root.is(tag) || strings.TrimSpace(root.text.String()) != "" {
		return headerFooterContent{}
	}
	if !onlyNamespaceAttributes(root) {
		return importedHeaderPreview(root)
	}
	texts := []string{}
	info := headerFooterContent{editable: true}
	for _, paragraph := range root.children {
		if !paragraph.is("p") || !onlyNamespaceAttributes(paragraph) || paragraph.child("pPr") != nil || strings.TrimSpace(paragraph.text.String()) != "" {
			info.editable = false
		}
		if !info.pageNumber && !info.totalPages && compactHeaderFields(paragraph.children) {
			info.pageNumber, info.totalPages, info.compactPageNumbers = true, true, true
			continue
		}
		if len(paragraph.children) == 1 {
			switch simplePageField(paragraph.children[0]) {
			case "PAGE":
				if !info.pageNumber && !info.totalPages {
					info.pageNumber = true
					continue
				}
			case "NUMPAGES":
				if !info.totalPages {
					info.totalPages = true
					continue
				}
			}
		}
		if info.pageNumber || info.totalPages {
			info.editable = false
		}
		for _, run := range paragraph.children {
			if !plainHeaderRun(run) {
				info.editable = false
			}
		}
		texts = append(texts, textContent(paragraph))
	}
	info.text = strings.Join(texts, "\n")
	if !validInlineText(info.text) || len(root.children) > 100 {
		return headerFooterContent{}
	}
	return info
}

func compactHeaderFields(nodes []*node) bool {
	if len(nodes) != 3 || simplePageField(nodes[0]) != "PAGE" || simplePageField(nodes[2]) != "NUMPAGES" {
		return false
	}
	separator := nodes[1]
	return plainHeaderRun(separator) && len(separator.children) == 1 && textContent(separator) == " / "
}

func plainHeaderRun(run *node) bool {
	if !run.is("r") || !onlyNamespaceAttributes(run) || strings.TrimSpace(run.text.String()) != "" {
		return false
	}
	for _, child := range run.children {
		if !child.is("t") || !plainTextAttributes(child) || len(child.children) != 0 {
			return false
		}
	}
	return true
}

func pageFieldInstruction(field *node) string {
	instruction := strings.ToUpper(strings.TrimSpace(field.attr("instr")))
	if instruction == "PAGE" || instruction == "NUMPAGES" {
		return instruction
	}
	return ""
}

func simplePageField(field *node) string {
	instruction := pageFieldInstruction(field)
	if !field.is("fldSimple") || instruction == "" || len(field.children) > 1 || strings.TrimSpace(field.text.String()) != "" {
		return ""
	}
	for _, attr := range field.attrs {
		if !isNamespaceAttribute(attr) && (attr.Name.Space != wordNS || attr.Name.Local != "instr" && attr.Name.Local != "dirty") {
			return ""
		}
	}
	if len(field.children) == 1 {
		run := field.children[0]
		if !plainHeaderRun(run) || len(run.children) != 1 {
			return ""
		}
	}
	return instruction
}

func onlyNamespaceAttributes(n *node) bool {
	for _, a := range n.attrs {
		if !isNamespaceAttribute(a) {
			return false
		}
	}
	return true
}

// Resolve references once per snapshot and omit inherited text duplicates. A
// bounded preview cannot turn a large or opaque header into an editable blank.
func (p *documentPackage) headerFooterCatalog(targets []sectionTarget) [][]HeaderFooterInfo {
	result := make([][]HeaderFooterInfo, len(targets))
	previous := map[string]HeaderFooterInfo{}
	relations := map[string]string{}
	if root, err := parseXML(p.partData("word/_rels/document.xml.rels", nil)); err == nil {
		for _, child := range root.children {
			kind := strings.TrimPrefix(attribute(child, "", "Type"), officeRelNS+"/")
			if kind != "header" && kind != "footer" || attribute(child, "", "TargetMode") == "External" {
				continue
			}
			target := attribute(child, "", "Target")
			if strings.HasPrefix(target, "/") {
				target = strings.TrimPrefix(path.Clean(target), "/")
			} else {
				target = path.Clean(path.Join("word", target))
			}
			relations[kind+":"+attribute(child, "", "Id")] = target
		}
	}
	cache := map[string]headerFooterContent{}
	remaining := 1 << 20
	for index, target := range targets {
		for _, kind := range []string{"header", "footer"} {
			for _, variant := range []string{"default", "first", "even"} {
				key := kind + ":" + variant
				info := HeaderFooterInfo{Kind: kind, Variant: variant, Linked: index > 0, Editable: true}
				ref, err := headerReference(target.props, kind, variant)
				if err != nil {
					info.Editable = false
				} else if ref == nil {
					if inherited, ok := previous[key]; ok {
						info.SourceSectionID = inherited.SourceSectionID
						info.Editable = inherited.Editable
						info.Truncated = inherited.Truncated
						info.PageNumber = inherited.PageNumber
						info.TotalPages = inherited.TotalPages
						info.CompactPageNumbers = inherited.CompactPageNumbers
					}
				} else {
					info.Linked = false
					info.SourceSectionID = target.info.ID
					filename := relations[kind+":"+attribute(ref, officeRelNS, "id")]
					item, ok := cache[filename]
					if !ok {
						item = plainHeader(p.partData(filename, nil), kind)
						cache[filename] = item
					}
					info.Text, info.Editable = item.text, item.editable && plainHeaderReference(ref)
					info.PageNumber = item.pageNumber
					info.TotalPages = item.totalPages
					info.CompactPageNumbers = item.compactPageNumbers
					if len(info.Text) > remaining {
						info.Text = ""
						info.Editable = false
						info.Truncated = true
					} else {
						remaining -= len(info.Text)
					}
				}
				previous[key] = info
				result[index] = append(result[index], info)
			}
		}
	}
	return result
}

// Every edit gets a fresh part and reference. A shared imported header is never
// overwritten through another section, and unrelated original parts stay intact.
func (p *documentPackage) patchHeaderFooters(raw string, updates []HeaderFooterUpdate, sectionIndex int, current []HeaderFooterInfo, changes map[string][]byte) (string, error) {
	if len(updates) > 6 {
		return "", fmt.Errorf("DOCX section permits six header/footer variants")
	}
	seen := map[string]bool{}
	for _, update := range updates {
		key := update.Kind + ":" + update.Variant
		if (update.Kind != "header" && update.Kind != "footer") || (update.Variant != "default" && update.Variant != "first" && update.Variant != "even") || seen[key] {
			return "", fmt.Errorf("invalid or duplicate DOCX header/footer variant")
		}
		seen[key] = true
		if update.LinkPrevious && (sectionIndex == 0 || update.Text != nil || update.PageNumber != nil || update.TotalPages != nil || update.CompactPageNumbers != nil) ||
			!update.LinkPrevious && (update.Text == nil || !validInlineText(*update.Text)) {
			return "", fmt.Errorf("DOCX header/footer requires text or a previous section link")
		}
		data := []byte(raw)
		root, err := parseXML(data)
		if err != nil {
			return "", err
		}
		ref, err := headerReference(root, update.Kind, update.Variant)
		if err != nil {
			return "", err
		}
		if ref != nil && !plainHeaderReference(ref) {
			return "", fmt.Errorf("opaque DOCX header/footer reference is protected")
		}

		replacement := ""
		if !update.LinkPrevious {
			pageNumber, totalPages, compact := false, false, false
			if ref != nil {
				filename := p.relatedPart(attribute(ref, officeRelNS, "id"), update.Kind, changes)
				content := plainHeader(p.partData(filename, changes), update.Kind)
				if !content.editable {
					return "", fmt.Errorf("formatted or protected DOCX header/footer cannot be flattened")
				}
				pageNumber, totalPages, compact = content.pageNumber, content.totalPages, content.compactPageNumbers
			} else {
				for _, slot := range current {
					if slot.Kind == update.Kind && slot.Variant == update.Variant {
						pageNumber, totalPages, compact = slot.PageNumber, slot.TotalPages, slot.CompactPageNumbers
						break
					}
				}
			}
			if update.PageNumber != nil {
				pageNumber = *update.PageNumber
			}
			if update.TotalPages != nil {
				totalPages = *update.TotalPages
			}
			if update.CompactPageNumbers != nil {
				compact = *update.CompactPageNumbers
				if compact && (!pageNumber || !totalPages) {
					return "", fmt.Errorf("compact DOCX page numbering requires PAGE and NUMPAGES")
				}
			}
			filename, err := p.addWordPart(changes, update.Kind, "rIdDocx"+update.Kind)
			if err != nil {
				return "", err
			}
			tag := "hdr"
			if update.Kind == "footer" {
				tag = "ftr"
			}
			var content strings.Builder
			content.WriteString(`<w:` + tag + ` xmlns:w="` + wordNS + `">`)
			for _, line := range strings.Split(*update.Text, "\n") {
				content.WriteString(`<w:p><w:r>` + inlineXML(line) + `</w:r></w:p>`)
			}
			if compact && pageNumber && totalPages {
				content.WriteString(`<w:p>`)
				content.WriteString(headerPageFieldXML("PAGE"))
				content.WriteString(`<w:r><w:t xml:space="preserve"> / </w:t></w:r>`)
				content.WriteString(headerPageFieldXML("NUMPAGES"))
				content.WriteString(`</w:p>`)
			} else {
				if pageNumber {
					content.WriteString(`<w:p>` + headerPageFieldXML("PAGE") + `</w:p>`)
				}
				if totalPages {
					content.WriteString(`<w:p>` + headerPageFieldXML("NUMPAGES") + `</w:p>`)
				}
			}
			content.WriteString(`</w:` + tag + `>`)
			changes[filename] = []byte(content.String())
			id := p.relationshipID(filename, changes)
			if id == "" {
				return "", fmt.Errorf("DOCX header/footer relationship was not created")
			}
			replacement = `<dwh:` + update.Kind + `Reference xmlns:dwh="` + wordNS + `" xmlns:r="` + officeRelNS + `" dwh:type="` + update.Variant + `" r:id="` + id + `"/>`
		}
		if ref != nil {
			raw = string(data[:ref.start]) + replacement + string(data[ref.end:])
		} else if replacement != "" {
			// References precede scalar section properties. Header references also precede
			// footer references, while each existing variant keeps its original order.
			at := root.inner
			for _, child := range root.children {
				if update.Kind == "header" && !child.is("headerReference") || update.Kind == "footer" && !child.is("headerReference") && !child.is("footerReference") {
					at = child.start
					break
				}
				at = child.end
			}
			raw = string(data[:at]) + replacement + string(data[at:])
		}
	}
	return raw, nil
}

func isNamespaceAttribute(a xml.Attr) bool {
	return a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns"
}

func plainHeaderReference(ref *node) bool {
	if len(ref.children) > 0 || strings.TrimSpace(ref.text.String()) != "" {
		return false
	}
	for _, a := range ref.attrs {
		if !isNamespaceAttribute(a) && !(a.Name.Space == wordNS && a.Name.Local == "type") && !(a.Name.Space == officeRelNS && a.Name.Local == "id") {
			return false
		}
	}
	return true
}

func headerPageFieldXML(instruction string) string {
	return `<w:fldSimple w:instr="` + instruction + `" w:dirty="true"><w:r><w:t>1</w:t></w:r></w:fldSimple>`
}
