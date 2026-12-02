package docx

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const numberingRelationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering"

var listKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
var listCounter = regexp.MustCompile(`%[1-9]`)

type listLevel struct {
	kind    string
	text    string
	style   string
	start   int
	legal   bool
	restart *int
	layout  *ListLevelLayout
}

type numberingCatalog struct {
	compoundSources    map[int]bool
	templates          map[int]*ListTemplate
	levels             map[int]map[int]listLevel
	maxID, maxAbstract int
}

func listInt(raw string, fallback int) int {
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || n < 0 {
		return fallback
	}
	return int(n)
}

func readListLevel(n *node) listLevel {
	start := listInt(n.child("start").attr("val"), 1)
	legal := n.child("isLgl")
	level := listLevel{kind: n.child("numFmt").attr("val"), text: n.child("lvlText").attr("val"),
		style: n.child("pStyle").attr("val"), start: start, legal: legal != nil && onOff(legal.attr("val"), true), layout: readListLevelLayout(n)}
	index := listInt(n.attr("ilvl"), 0)
	restart := listInt(n.child("lvlRestart").attr("val"), -1)
	if restart >= 0 && restart <= min(index, 7) {
		level.restart = &restart
	}
	return level
}

func readNumbering(root *node) numberingCatalog {
	c := numberingCatalog{levels: map[int]map[int]listLevel{}, compoundSources: map[int]bool{}, templates: map[int]*ListTemplate{}, maxAbstract: -1}
	if root == nil || !root.is("numbering") {
		return c
	}
	abstracts := map[int]map[int]listLevel{}
	templates := map[int]*ListTemplate{}
	compoundAbstracts := map[int]bool{}
	for _, n := range root.children {
		if !n.is("abstractNum") {
			continue
		}
		id := listInt(n.attr("abstractNumId"), -1)
		if id < 0 {
			continue
		}
		c.maxAbstract = max(c.maxAbstract, id)
		levels := map[int]listLevel{}
		for _, level := range n.children {
			index := listInt(level.attr("ilvl"), -1)
			if level.is("lvl") && index >= 0 && index <= 8 {
				levels[index] = readListLevel(level)
			}
		}
		if _, duplicate := abstracts[id]; duplicate {
			delete(templates, id)
		} else if template := portableListTemplate(n, levels); template != nil {
			templates[id] = template
		}
		abstracts[id] = levels
		var top, child int
		validCompoundProperties := true
		for _, level := range n.children {
			if !level.is("lvl") {
				continue
			}
			index := listInt(level.attr("ilvl"), -1)
			switch index {
			case 0:
				top++
			case 1:
				child++
			default:
				continue
			}
			start := listInt(level.child("start").attr("val"), -1)
			link := level.child("pStyle")
			validCompoundProperties = validCompoundProperties && countChild(level, "pStyle") <= 1 &&
				(link == nil || len(link.children) == 0 && styleText(link.attr("val"), false)) &&
				countChild(level, "start") == 1 && start >= 1 && start <= 9999 &&
				countChild(level, "numFmt") == 1 && countChild(level, "lvlText") == 1
		}
		compoundAbstracts[id] = top == 1 && child == 1 && validCompoundProperties && levels[0].kind == "decimal" && levels[0].text == "%1." &&
			levels[1].kind == "decimal" && levels[1].text == "%1.%2." && !levels[0].legal && !levels[1].legal &&
			levels[1].restart == nil && n.child("numStyleLink") == nil && n.child("styleLink") == nil
	}
	for _, n := range root.children {
		if !n.is("num") {
			continue
		}
		id := listInt(n.attr("numId"), 0)
		if id <= 0 {
			continue
		}
		c.maxID = max(c.maxID, id)
		levels := map[int]listLevel{}
		abstract := listInt(n.child("abstractNumId").attr("val"), -1)
		c.maxAbstract = max(c.maxAbstract, abstract)
		for k, v := range abstracts[abstract] {
			levels[k] = v
		}
		for _, override := range n.children {
			index := listInt(override.attr("ilvl"), -1)
			if !override.is("lvlOverride") || index < 0 || index > 8 {
				continue
			}
			level, ok := levels[index]
			if child := override.child("lvl"); child != nil {
				overrideLevel := readListLevel(child)
				// Word uses the abstract level's restart rule even when an instance overrides its format.
				overrideLevel.restart = level.restart
				level, ok = overrideLevel, true
			}
			if ok {
				level.start = listInt(override.child("startOverride").attr("val"), level.start)
				levels[index] = level
			}
		}
		if _, duplicate := c.levels[id]; duplicate {
			delete(c.templates, id)
		} else if template := templates[abstract]; template != nil && len(n.children) == 1 &&
			portableListXML(n, "numId", "abstractNumId") && portableListXML(n.child("abstractNumId"), "val", "") {
			c.templates[id] = template
		}
		c.levels[id] = levels
		if compoundAbstracts[abstract] && countChild(n, "lvlOverride") == 0 {
			c.compoundSources[id] = true
		}
	}
	return c
}

func listStartLimit(kind string) int {
	switch kind {
	case "bullet":
		return 1
	case "decimal":
		return 9999
	case "upperRoman", "lowerRoman":
		return 3999
	case "upperLetter", "lowerLetter":
		return 702
	default:
		return 0
	}
}

func restartableListLevel(levels map[int]listLevel, index, start int) bool {
	level := levels[index]
	token := "%" + strconv.Itoa(index+1)
	if level.kind == "bullet" || start > listStartLimit(level.kind) || !strings.Contains(level.text, token) {
		return false
	}
	if index == 0 {
		return true
	}
	if listCounter.MatchString(strings.ReplaceAll(level.text, token, "")) {
		return false
	}
	for child, definition := range levels {
		if child > index && strings.Contains(definition.text, token) {
			return false
		}
	}
	return true
}

// Numbering instances are append-only. Starting a new list never mutates the
// shared instance or abstract definition of an unrelated paragraph.
func (p *documentPackage) prepareNumbering(ops []Operation, changes map[string][]byte) (map[string]int, numberingCatalog, error) {
	var defs []ListDefinition
	keys := map[string]int{}
	for _, op := range ops {
		d := op.ListDefinition
		if op.Type != "define_list" {
			if d != nil {
				return nil, numberingCatalog{}, fmt.Errorf("list definition requires define_list")
			}
			continue
		}
		if d == nil || op.TargetID != "" || op.EndTargetID != "" || op.ExpectedText != "" || op.Text != "" || op.Paragraphs != nil ||
			!listKey.MatchString(d.Key) {
			return nil, numberingCatalog{}, fmt.Errorf("invalid DOCX list definition")
		}
		if d.SourceID != 0 {
			if d.SourceID < 0 || d.Kind != "" || d.Compound || d.Level < 0 || d.Level > 8 || d.Start < 1 {
				return nil, numberingCatalog{}, fmt.Errorf("DOCX list restart requires an existing list ID and starting number")
			}
		} else {
			limit := listStartLimit(d.Kind)
			if limit == 0 || d.Level != 0 || d.Start < 0 || d.Start > limit || d.Compound && d.Kind == "bullet" {
				return nil, numberingCatalog{}, fmt.Errorf("invalid DOCX list format or starting number")
			}
		}
		defs = append(defs, *d)
	}
	if len(defs) > 32 {
		return nil, numberingCatalog{}, fmt.Errorf("DOCX batch permits at most 32 new lists")
	}
	filename := p.numberingPath
	data := p.partData(filename, changes)
	var root *node
	var err error
	if data != nil {
		root, err = parseXML(data)
		if err != nil || !root.is("numbering") {
			return nil, numberingCatalog{}, fmt.Errorf("invalid DOCX numbering part")
		}
	}
	catalog := readNumbering(root)
	if len(defs) == 0 {
		return keys, catalog, nil
	}
	if root == nil {
		filename, err = p.addWordPart(changes, "numbering", "rIdDocxNumbering")
		if err != nil {
			return nil, numberingCatalog{}, err
		}
		data = []byte(`<w:numbering xmlns:w="` + wordNS + `"></w:numbering>`)
		root, _ = parseXML(data)
	}
	// A new definition must not give a previously dangling body or style
	// reference a meaning. Numbering IDs are shared across stories.
	for _, part := range p.parts {
		if !strings.HasSuffix(part.header.Name, ".xml") || !strings.Contains(string(part.data), "numId") {
			continue
		}
		n, e := parseXML(part.data)
		if e != nil {
			return nil, numberingCatalog{}, e
		}
		var visit func(*node)
		visit = func(n *node) {
			if n.is("numId") {
				catalog.maxID = max(catalog.maxID, listInt(n.attr("val"), 0))
			}
			for _, child := range n.children {
				visit(child)
			}
		}
		visit(n)
	}
	if catalog.maxID > 2147483647-len(defs) || catalog.maxAbstract > 2147483647-len(defs) {
		return nil, numberingCatalog{}, fmt.Errorf("DOCX numbering identifiers exhausted")
	}
	var abstractXML, instanceXML strings.Builder
	for _, d := range defs {
		if keys[d.Key] != 0 {
			return nil, numberingCatalog{}, fmt.Errorf("duplicate DOCX list key")
		}
		catalog.maxID++
		catalog.maxAbstract++
		id, abstract := catalog.maxID, catalog.maxAbstract
		keys[d.Key] = id
		if d.SourceID != 0 {
			source := catalog.levels[d.SourceID]
			if d.parentNumber == 0 && !restartableListLevel(source, d.Level, d.Start) ||
				d.parentNumber > 0 && (!catalog.compoundSources[d.SourceID] || d.Level != 1) {
				return nil, numberingCatalog{}, fmt.Errorf("unsupported DOCX list for restart or invalid starting number")
			}
			copiedAbstract, instance, err := copyListWithStart(root, data, d, id, abstract)
			if err != nil {
				return nil, numberingCatalog{}, err
			}
			levels := make(map[int]listLevel, len(source))
			for index, original := range source {
				levels[index] = original
			}
			if d.parentNumber > 0 {
				parent := levels[0]
				parent.start = d.parentNumber
				levels[0] = parent
			}
			level := source[d.Level]
			level.start = d.Start
			levels[d.Level] = level
			catalog.levels[id] = levels
			if len(data)+abstractXML.Len()+instanceXML.Len()+len(instance)+len(copiedAbstract) > maxPartBytes {
				return nil, numberingCatalog{}, fmt.Errorf("DOCX numbering part exceeds limit")
			}
			abstractXML.WriteString(copiedAbstract)
			instanceXML.WriteString(instance)
			continue
		}
		levels := map[int]listLevel{}
		fmt.Fprintf(&abstractXML, `<w:abstractNum xmlns:w="%s" w:abstractNumId="%d"><w:multiLevelType w:val="multilevel"/>`, wordNS, abstract)
		for level := 0; level < 9; level++ {
			label := templateListLabel(d.Kind, d.Compound, level)
			start := 1
			if level == 0 {
				start = max(1, d.Start)
			}
			levels[level] = listLevel{kind: d.Kind, text: label, start: start}
			left := 720 + level*360
			fmt.Fprintf(&abstractXML, `<w:lvl w:ilvl="%d"><w:start w:val="%d"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:tabs><w:tab w:val="num" w:pos="%d"/></w:tabs><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, level, start, d.Kind, label, left, left)
		}
		abstractXML.WriteString("</w:abstractNum>")
		fmt.Fprintf(&instanceXML, `<w:num xmlns:w="%s" w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, wordNS, id, abstract)
		catalog.levels[id] = levels
	}
	firstNum, lastNum := root.endStart, root.endStart
	for _, n := range root.children {
		if n.is("num") || n.is("numIdMacAtCleanup") {
			firstNum = min(firstNum, n.start)
		}
		if n.is("numIdMacAtCleanup") {
			lastNum = min(lastNum, n.start)
		}
	}
	if strings.HasSuffix(string(data[root.start:root.inner]), "/>") {
		data, err = appendXMLChild(data, abstractXML.String()+instanceXML.String())
		if err != nil {
			return nil, numberingCatalog{}, err
		}
	} else {
		data = []byte(string(data[:firstNum]) + abstractXML.String() + string(data[firstNum:lastNum]) + instanceXML.String() + string(data[lastNum:]))
	}
	if len(data) > maxPartBytes {
		return nil, numberingCatalog{}, fmt.Errorf("DOCX numbering part exceeds limit")
	}
	changes[filename] = data
	return keys, catalog, nil
}

func resolveParagraphLists(op Operation, keys map[string]int, catalog numberingCatalog) (Operation, error) {
	var copied bool
	for i, paragraph := range op.Paragraphs {
		if paragraph.Format == nil || paragraph.Format.List == nil {
			continue
		}
		list := *paragraph.Format.List
		if list.Level < 0 || list.Level > 8 || list.ID < 0 || list.Key == "" && list.ID == 0 && list.Level != 0 {
			return op, fmt.Errorf("invalid DOCX list reference")
		}
		if list.Key != "" {
			if list.ID != 0 || keys[list.Key] == 0 {
				return op, fmt.Errorf("unknown or ambiguous DOCX list key")
			}
			list.ID, list.Key = keys[list.Key], ""
		}
		if _, ok := catalog.levels[list.ID][list.Level]; list.ID > 0 && !ok {
			return op, fmt.Errorf("unknown DOCX list ID or level")
		}
		if !copied {
			op.Paragraphs = append([]ParagraphContent(nil), op.Paragraphs...)
			copied = true
		}
		f := *paragraph.Format
		f.List = &list
		op.Paragraphs[i].Format = &f
	}
	return op, nil
}

func patchParagraphList(existing *node, data []byte, list *ParagraphList) (string, error) {
	if list.Key != "" {
		return "", fmt.Errorf("unresolved DOCX list key")
	}
	open, close := `<dwf:numPr xmlns:dwf="`+wordNS+`">`, `</dwf:numPr>`
	if existing != nil {
		open, close = scopedOpening(existing, data, false)
		for _, child := range existing.children {
			if !child.is("numId") && !child.is("ilvl") {
				return "", fmt.Errorf("protected DOCX numbering cannot be changed")
			}
		}
		if countChild(existing, "numId") > 1 || countChild(existing, "ilvl") > 1 {
			return "", fmt.Errorf("duplicate DOCX list reference")
		}
	}
	level := ""
	if list.ID != 0 {
		patched, err := patchProperty(existing.child("ilvl"), data, "ilvl", map[string]string{"val": strconv.Itoa(list.Level)}, nil)
		if err != nil {
			return "", err
		}
		level = patched
	}
	id, err := patchProperty(existing.child("numId"), data, "numId", map[string]string{"val": strconv.Itoa(list.ID)}, nil)
	if err != nil {
		return "", err
	}
	return open + level + id + close, nil
}

// Imported formats without a supported counter algorithm remain visible as
// labels with their format token, rather than inventing a decimal equivalent.
func listCatalog(c numberingCatalog) []ListInfo {
	ids := make([]int, 0, len(c.levels))
	for id := range c.levels {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	if len(ids) > 500 {
		ids = ids[:500]
	}
	result := make([]ListInfo, 0, len(ids))
	for _, id := range ids {
		info := ListInfo{ID: id, Levels: []ListLevelInfo{}, Template: c.templates[id]}
		for level := 0; level <= 8; level++ {
			if definition, ok := c.levels[id][level]; ok {
				info.Levels = append(info.Levels, ListLevelInfo{Level: level, Kind: definition.kind, Text: definition.text, Start: definition.start, Legal: definition.legal, Restart: definition.restart, Layout: definition.layout})
			}
		}
		result = append(result, info)
	}
	return result
}

func formatListNumber(value int, format string) string {
	switch format {
	case "decimal", "bullet":
		return strconv.Itoa(value)
	case "upperLetter", "lowerLetter":
		if value < 1 || value > 702 {
			return ""
		}
		// Word repeats letters at each block of 26: Y, Z, AA, BB.
		base := 'A'
		if format == "lowerLetter" {
			base = 'a'
		}
		return strings.Repeat(string(base+rune((value-1)%26)), (value-1)/26+1)
	case "upperRoman", "lowerRoman":
		if value < 1 || value > 3999 {
			return ""
		}
		var out strings.Builder
		for _, digit := range []struct {
			number int
			symbol string
		}{
			{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"}, {100, "C"}, {90, "XC"}, {50, "L"},
			{40, "XL"}, {10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"},
		} {
			for value >= digit.number {
				out.WriteString(digit.symbol)
				value -= digit.number
			}
		}
		if format == "lowerRoman" {
			return strings.ToLower(out.String())
		}
		return out.String()
	default:
		return ""
	}
}

func applyListLabels(blocks []Block, c numberingCatalog) {
	counters := map[int][9]int{}
	visit := func(p *Paragraph) {
		if p.List == nil || p.List.ID == 0 || p.List.Level < 0 || p.List.Level > 8 {
			return
		}
		id, level := p.List.ID, p.List.Level
		definition, ok := c.levels[id][level]
		if !ok {
			return
		}
		values := counters[id]
		if values[level] == 0 {
			values[level] = max(1, definition.start)
		} else {
			values[level]++
		}
		for i := level + 1; i < len(values); i++ {
			restart := c.levels[id][i].restart
			if restart == nil || level+1 <= *restart {
				values[i] = 0
			}
		}
		counters[id] = values
		label := definition.text
		for i := 0; i <= 8; i++ {
			token := "%" + strconv.Itoa(i+1)
			if !strings.Contains(label, token) {
				continue
			}
			format := c.levels[id][i].kind
			if definition.legal {
				format = "decimal"
			}
			n := values[i]
			if n == 0 {
				n = max(1, c.levels[id][i].start)
			}
			formatted := formatListNumber(n, format)
			if formatted == "" {
				p.ListLabel = "[" + definition.kind + "]"
				return
			}
			label = strings.ReplaceAll(label, token, formatted)
		}
		if len(label) <= 240 {
			p.ListLabel = label
		}
	}
	for i := range blocks {
		b := &blocks[i]
		if b.Paragraph != nil {
			visit(b.Paragraph)
		}
		for r := range b.Rows {
			for cell := range b.Rows[r].Cells {
				for p := range b.Rows[r].Cells[cell].Paragraphs {
					visit(&b.Rows[r].Cells[cell].Paragraphs[p])
				}
			}
		}
	}
}
