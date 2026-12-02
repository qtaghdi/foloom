package docx

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const (
	MailMergeMaxRows    = 100
	MailMergeMaxColumns = 64
	mailMergeMaxFields  = 128
	mailMergeMaxOutput  = 256 << 20
)

// MailMergeBinding maps one template field to one named first-row column.
type MailMergeBinding struct {
	Field  string `json:"field"`
	Column string `json:"column"`
}

// MailMergePreview is safe to show before generating output. FirstRow is
// intentionally local recipient data, so callers must not send it to telemetry.
type MailMergePreview struct {
	Fields   []string           `json:"fields"`
	Columns  []string           `json:"columns"`
	Mappings []MailMergeBinding `json:"mappings"`
	Rows     int                `json:"rows"`
	FirstRow map[string]string  `json:"firstRow"`
	Problems []string           `json:"problems"`
}

type mailMergeField struct {
	name       string
	start, end int
	styledRun  *node
}

// MailMergeBatch holds a read-only template and a validated generation plan.
// None of the source or output paths are ever written by this layer.
type MailMergeBatch struct {
	pkg     *documentPackage
	fields  []mailMergeField
	rows    [][]string
	mapping map[string]int
}

func PreviewMailMerge(template string, columns []string, rows [][]string, bindings []MailMergeBinding) (MailMergePreview, *MailMergeBatch, error) {
	var preview MailMergePreview
	content, err := readFile(template)
	if err != nil {
		return preview, nil, err
	}
	pkg, err := loadPackage(content)
	if err != nil {
		return preview, nil, err
	}
	if pkg.protection != "" {
		return preview, nil, fmt.Errorf("protected DOCX templates cannot be merged")
	}
	fields, err := findMailMergeFields(pkg)
	if err != nil {
		return preview, nil, err
	}

	preview = MailMergePreview{
		Fields: []string{}, Columns: []string{}, Rows: len(rows),
		FirstRow: map[string]string{}, Problems: []string{}, Mappings: []MailMergeBinding{},
	}
	known := map[string]bool{}
	for _, field := range fields {
		if !known[field.name] {
			known[field.name] = true
			preview.Fields = append(preview.Fields, field.name)
		}
	}
	if len(columns) < 1 || len(columns) > MailMergeMaxColumns {
		return preview, nil, fmt.Errorf("mail merge needs 1–%d columns", MailMergeMaxColumns)
	}
	if len(rows) < 1 || len(rows) > MailMergeMaxRows {
		return preview, nil, fmt.Errorf("mail merge needs 1–%d data rows", MailMergeMaxRows)
	}
	positions := map[string]int{}
	for i, name := range columns {
		name = strings.TrimSpace(name)
		preview.Columns = append(preview.Columns, name)
		switch previous, exists := positions[name]; {
		case name == "" || !validText(name) || len(name) > 256:
			preview.Problems = append(preview.Problems, fmt.Sprintf("column %d has a blank or invalid heading", i+1))
		case exists:
			preview.Problems = append(preview.Problems, fmt.Sprintf("duplicate column heading %q", name))
			if previous != -1 {
				positions[name] = -1
			}
		default:
			positions[name] = i
		}
	}
	stripFormatting := strings.NewReplacer("\r", "", "\n", "", "\t", "")
	for i, row := range rows {
		if len(row) != len(columns) {
			return preview, nil, fmt.Errorf("data row %d has %d cells for %d columns", i+1, len(row), len(columns))
		}
		for j, value := range row {
			if !validText(stripFormatting.Replace(value)) || len(value) > maxTextBytes {
				return preview, nil, fmt.Errorf("data row %d column %d contains invalid or oversized text", i+1, j+1)
			}
		}
	}

	mapping := map[string]int{}
	seen := map[string]bool{}
	for _, binding := range bindings {
		field, column := binding.Field, strings.TrimSpace(binding.Column)
		if !known[field] {
			preview.Problems = append(preview.Problems, fmt.Sprintf("unknown template field %q", field))
			continue
		}
		if seen[field] {
			preview.Problems = append(preview.Problems, fmt.Sprintf("duplicate mapping for field %q", field))
			continue
		}
		seen[field] = true
		position, ok := positions[column]
		if !ok || position < 0 {
			preview.Problems = append(preview.Problems, fmt.Sprintf("field %q needs an existing, unique column (got %q)", field, column))
			continue
		}
		mapping[field] = position
		preview.Mappings = append(preview.Mappings, MailMergeBinding{Field: field, Column: column})
		preview.FirstRow[field] = rows[0][position]
	}
	for _, field := range preview.Fields {
		if !seen[field] {
			preview.Problems = append(preview.Problems, fmt.Sprintf("missing mapping for field %q", field))
		}
	}
	if len(preview.Problems) > 0 {
		return preview, nil, nil
	}
	return preview, &MailMergeBatch{pkg: pkg, fields: fields, rows: rows, mapping: mapping}, nil
}

// Generate validates every output package and calls emit in source-row order.
// The caller can stage all files before publishing them as a batch.
func (b *MailMergeBatch) Generate(emit func(int, []byte) error) error {
	size := 0
	for i, row := range b.rows {
		xmlSize, offset := len(b.pkg.document), 0
		var document strings.Builder
		for _, field := range b.fields {
			value := mailMergeRun(b.pkg.document, field.styledRun, row[b.mapping[field.name]])
			xmlSize += len(value) - (field.end - field.start)
			if xmlSize > maxPartBytes {
				return fmt.Errorf("generated record %d exceeds document part limit", i+1)
			}
			document.Write(b.pkg.document[offset:field.start])
			document.WriteString(value)
			offset = field.end
		}
		document.Write(b.pkg.document[offset:])
		content, err := b.pkg.serializeParts([]byte(document.String()), nil)
		if err != nil {
			return err
		}
		size += len(content)
		if size > mailMergeMaxOutput {
			return fmt.Errorf("generated mail merge exceeds 256 MiB total output")
		}
		candidate, err := loadPackage(content)
		if err != nil {
			return fmt.Errorf("validate generated record %d: %w", i+1, err)
		}
		if _, _, _, err := inspect(candidate.document, "mail-merge", 1); err != nil {
			return fmt.Errorf("inspect generated record %d: %w", i+1, err)
		}
		if err := emit(i+1, content); err != nil {
			return err
		}
	}
	return nil
}

var mailMergeInstruction = regexp.MustCompile(`(?i)^MERGEFIELD[\s]+(?:"([^"\\]+)"|([^\s"\\]+))(?:[\s]+\\\*[\s]+MERGEFORMAT)?$`)

func mergeFieldName(instruction string) (name string, isMerge bool) {
	// Field prefixes with missing arguments must still stop the batch.
	instruction = strings.TrimSpace(instruction)
	tokens := strings.Fields(instruction)
	if len(tokens) == 0 || !strings.EqualFold(tokens[0], "MERGEFIELD") {
		return "", false
	}
	match := mailMergeInstruction.FindStringSubmatch(instruction)
	if match == nil {
		return "", true
	}
	name = match[1] + match[2]
	if strings.TrimSpace(name) != name || len(name) > 256 || !validText(name) {
		return "", true
	}
	return name, true
}

func collectMailMergeInstruction(n *node, b *strings.Builder) {
	if n.is("instrText") || n.is("delInstrText") {
		b.WriteString(n.text.String())
	}
	for _, child := range n.children {
		collectMailMergeInstruction(child, b)
	}
}

func findMailMergeFields(pkg *documentPackage) ([]mailMergeField, error) {
	var fields []mailMergeField
	matched := map[*node]bool{}
	unsupported := fmt.Errorf("template contains an unsupported or locked MERGEFIELD")
	var walk func(*node, bool) error
	walk = func(n *node, document bool) error {
		if n.is("mailMerge") {
			return fmt.Errorf("use a disconnected template without a saved mail merge data source")
		}
		if n.is("p") {
			paragraphFields, err := mergeComplexFields(n, matched, document)
			if err != nil {
				return err
			}
			fields = append(fields, paragraphFields...)
		}
		if n.is("fldSimple") {
			name, isMerge := mergeFieldName(n.attr("instr"))
			if isMerge {
				var cached *node
				if len(n.children) == 1 {
					cached = n.children[0]
				}
				if !document || !mailMergeParagraph(n.parent) || name == "" ||
					!mergeAttributes(n, "instr", "dirty") || strings.TrimSpace(n.text.String()) != "" ||
					!mergeRun(cached, "t") || mailMergeRawComment(n, n) {
					return unsupported
				}
				fields = append(fields, mailMergeField{name, n.start, n.end, cached})
			}
		}
		if (n.is("instrText") || n.is("delInstrText")) && !matched[n] {
			if _, isMerge := mergeFieldName(n.text.String()); isMerge {
				return unsupported
			}
		}
		if len(fields) > mailMergeMaxFields {
			return fmt.Errorf("template exceeds %d MERGEFIELD occurrences", mailMergeMaxFields)
		}
		for _, child := range n.children {
			if err := walk(child, document); err != nil {
				return err
			}
		}
		return nil
	}
	for _, part := range pkg.parts {
		name := strings.ToLower(part.header.Name)
		if !strings.HasPrefix(name, "word/") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		root, err := parseXML(part.data)
		if err != nil {
			return nil, err
		}
		if err := walk(root, name == "word/document.xml"); err != nil {
			return nil, err
		}
	}
	if len(fields) == 0 || len(fields) > mailMergeMaxFields {
		return nil, fmt.Errorf("template needs 1–%d supported MERGEFIELD occurrences", mailMergeMaxFields)
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].start < fields[j].start })
	return fields, nil
}

// Only regular body/table paragraphs may be changed. Native review wrappers,
// hyperlinks, content controls and headers/footers are not merge targets.
func mailMergeParagraph(n *node) bool {
	if n == nil || !n.is("p") || n.has("ins") || n.has("del") || n.has("moveFrom") || n.has("moveTo") {
		return false
	}
	for n = n.parent; n != nil; n = n.parent {
		if n.is("body") {
			return true
		}
		if !n.is("tc") && !n.is("tr") && !n.is("tbl") {
			return false
		}
	}
	return false
}

func mergeAttributes(n *node, allow ...string) bool {
	for _, a := range n.attrs {
		if isNamespaceAttribute(a) {
			continue
		}
		ok := false
		for _, name := range allow {
			ok = ok || a.Name.Space == wordNS && a.Name.Local == name
		}
		if !ok {
			return false
		}
	}
	return true
}

func mergeRun(run *node, payload string) bool {
	if run == nil || !run.is("r") || strings.TrimSpace(run.text.String()) != "" {
		return false
	}
	children := run.children
	if len(children) > 1 && children[0].is("rPr") && !children[0].has("rPrChange") {
		children = children[1:]
	}
	if len(children) != 1 || !children[0].is(payload) || len(children[0].children) > 0 {
		return false
	}
	if payload == "fldChar" {
		return mergeAttributes(children[0], "fldCharType", "dirty")
	}
	return plainTextAttributes(children[0])
}

func mergeComplexFields(p *node, matched map[*node]bool, document bool) ([]mailMergeField, error) {
	var fields []mailMergeField
	children := p.children
	for start := 0; start < len(children); start++ {
		begin := children[start].child("fldChar")
		if begin.attr("fldCharType") != "begin" {
			continue
		}
		depth, end, separator := 1, start+1, -1
		nesting := false
		var instruction strings.Builder
		for ; end < len(children); end++ {
			current := children[end]
			switch current.child("fldChar").attr("fldCharType") {
			case "begin":
				depth++
				nesting = true
			case "end":
				depth--
			case "separate":
				if depth == 1 && separator == -1 {
					separator = end
				}
			}
			if depth == 0 {
				break
			}
			if separator == -1 {
				collectMailMergeInstruction(current, &instruction)
			}
		}
		name, isMerge := mergeFieldName(instruction.String())
		if !isMerge {
			// Keep scanning the nested content for merge fields so it cannot be
			// applied silently as part of a larger nonmerge expression.
			if nesting {
				var nested strings.Builder
				for j := start + 1; j < end; j++ {
					collectMailMergeInstruction(children[j], &nested)
				}
				if strings.Contains(strings.ToUpper(nested.String()), "MERGEFIELD") {
					return nil, fmt.Errorf("nested MERGEFIELD is unsupported")
				}
			}
			start = end
			continue
		}

		if !document || !mailMergeParagraph(p) || name == "" || nesting || end >= len(children) ||
			!mergeRun(children[start], "fldChar") || !mergeRun(children[end], "fldChar") ||
			mailMergeRawComment(children[start], children[end]) {
			return nil, fmt.Errorf("template contains an unsupported or locked complex MERGEFIELD")
		}
		instructionsEnd := end
		if separator >= 0 {
			instructionsEnd = separator
			if !mergeRun(children[separator], "fldChar") {
				return nil, fmt.Errorf("unsupported MERGEFIELD separator")
			}
		}
		for j := start + 1; j < instructionsEnd; j++ {
			if !mergeRun(children[j], "instrText") {
				return nil, fmt.Errorf("unsupported MERGEFIELD instruction runs")
			}
			matched[children[j].child("instrText")] = true
		}
		styledRun := children[start]
		if styledRun.child("rPr") == nil && start+1 < instructionsEnd {
			styledRun = children[start+1]
		}
		if separator >= 0 {
			for j := separator + 1; j < end; j++ {
				if !mergeRun(children[j], "t") {
					return nil, fmt.Errorf("unsupported MERGEFIELD result runs")
				}
				if j == separator+1 {
					styledRun = children[j]
				} else if !sameMergeFormat(p, styledRun, children[j]) {
					return nil, fmt.Errorf("mixed formatting in MERGEFIELD result runs is unsupported")
				}
			}
		}
		fields = append(fields, mailMergeField{name, children[start].start, children[end].end, styledRun})
		start = end
	}
	return fields, nil
}

func mailMergeRawComment(first, last *node) bool {
	p := first
	for p.parent != nil {
		p = p.parent
	}
	return strings.Contains(string(p.source[first.start:last.end]), "<!--")
}

func sameMergeFormat(p, a, b *node) bool {
	for p.parent != nil {
		p = p.parent
	}
	left, right := a.child("rPr"), b.child("rPr")
	if left == nil || right == nil {
		return left == right
	}
	return string(p.source[left.start:left.end]) == string(p.source[right.start:right.end])
}

func mailMergeRun(source []byte, run *node, value string) string {
	opening, closing := scopedOpening(run, source, false)
	styleXML := ""
	if style := run.child("rPr"); style != nil {
		styleXML = string(source[style.start:style.end])
	}
	value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	return opening + styleXML + inlineXML(value) + closing
}
