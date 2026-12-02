package docx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const customXMLStoreNS = "http://schemas.openxmlformats.org/officeDocument/2006/customXml"
const customXMLPropertiesType = "application/vnd.openxmlformats-officedocument.customxmlproperties+xml"

var bindingUUID = regexp.MustCompile(`^\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}$`)
var bindingStep = regexp.MustCompile(`^(?:([A-Za-z_][A-Za-z0-9_.-]*):)?([A-Za-z_][A-Za-z0-9_.-]*)(?:\[1\])?$`)
var bindingPrefix = regexp.MustCompile(`^xmlns:([A-Za-z_][A-Za-z0-9_.-]*)\s*=\s*(?:'([^']*)'|"([^"]*)")`)

type boundControlLeaf struct {
	part string
	raw  []byte
	node *node
}

// Match only a sequence of absolute element steps. No XPath expressions are
// evaluated and same-name siblings are ambiguous even with a [1] predicate.
func bindingElementNames(binding *node) []xml.Name {
	if len(binding.children) != 0 || strings.TrimSpace(binding.text.String()) != "" {
		return nil
	}
	for _, attr := range binding.attrs {
		if isNamespaceAttribute(attr) {
			continue
		}
		if attr.Name.Space != wordNS || attr.Name.Local != "prefixMappings" &&
			attr.Name.Local != "xpath" && attr.Name.Local != "storeItemID" {
			return nil
		}
	}
	prefixes := make(map[string]string)
	mappings := strings.TrimSpace(binding.attr("prefixMappings"))
	if len(mappings) > 1024 {
		return nil
	}
	for mappings != "" {
		match := bindingPrefix.FindStringSubmatch(mappings)
		if match == nil || prefixes[match[1]] != "" || match[1] == "xml" || match[1] == "xmlns" {
			return nil
		}
		namespace := match[2] + match[3]
		if namespace == "" || strings.IndexAny(namespace, " \t\r\n") >= 0 {
			return nil
		}
		prefixes[match[1]] = namespace
		rest := mappings[len(match[0]):]
		mappings = strings.TrimSpace(rest)
		if mappings != "" && mappings == rest {
			return nil
		}
	}
	xpath, absolute := strings.CutPrefix(binding.attr("xpath"), "/")
	if !absolute || len(xpath) > 512 {
		return nil
	}
	steps := strings.Split(xpath, "/")
	if len(steps) > 12 {
		return nil
	}
	names := make([]xml.Name, 0, len(steps))
	for _, step := range steps {
		match := bindingStep.FindStringSubmatch(step)
		if match == nil || match[1] != "" && prefixes[match[1]] == "" {
			return nil
		}
		names = append(names, xml.Name{Space: prefixes[match[1]], Local: match[2]})
	}
	return names
}

func boundElement(root *node, names []xml.Name) *node {
	if len(names) == 0 || root.name != names[0] {
		return nil
	}
	for _, name := range names[1:] {
		var found *node
		for _, child := range root.children {
			if child.name == name {
				if found != nil {
					return nil
				}
				found = child
			}
		}
		if found == nil {
			return nil
		}
		root = found
	}
	return root
}

type controlStoreRelation struct {
	from string
	kind string
}

type bindingPartIndex struct {
	parts      map[string][]byte
	names      map[string]string
	props      map[string]int
	incoming   map[string][]controlStoreRelation
	owners     map[string]int
	stores     map[string]int
	controlIDs map[int64]int
}

func (p *documentPackage) bindingParts() *bindingPartIndex {
	idx := &bindingPartIndex{
		parts: make(map[string][]byte), names: make(map[string]string), props: make(map[string]int), incoming: make(map[string][]controlStoreRelation),
		owners: make(map[string]int), stores: make(map[string]int), controlIDs: make(map[int64]int),
	}
	for _, item := range p.parts {
		name := item.header.Name
		key := strings.ToLower(name)
		if _, exists := idx.parts[key]; exists {
			return nil
		}
		idx.parts[key], idx.names[key] = item.data, name
		if strings.HasSuffix(name, ".rels") {
			root, err := parseXML(item.data)
			if err != nil {
				return nil
			}
			from := path.Join(path.Dir(path.Dir(name)), strings.TrimSuffix(path.Base(name), ".rels"))
			for _, rel := range root.children {
				if attribute(rel, "", "TargetMode") == "External" {
					continue
				}
				target := attribute(rel, "", "Target")
				resolved := path.Clean(path.Join(path.Dir(from), target))
				if from == "." {
					resolved = path.Clean(target)
				}
				if strings.HasPrefix(target, "/") {
					resolved = strings.TrimPrefix(path.Clean(target), "/")
				}
				resolved = strings.ToLower(resolved)
				kind := attribute(rel, "", "Type")
				if kind == officeRelNS+"/customXmlProps" {
					idx.props[strings.ToLower(from)]++
				}
				if strings.HasPrefix(resolved, "customxml/") {
					idx.incoming[resolved] = append(idx.incoming[resolved], controlStoreRelation{from, kind})
				}
			}
		}
		// Consider Word bindings in every part, even variants stored in a
		// different namespace or a story with a nonstandard part name.
		if !bytes.Contains(item.data, []byte("dataBinding")) && !bytes.Contains(item.data, []byte("datastoreItem")) &&
			!bytes.Contains(item.data, []byte("sdtPr")) {
			continue
		}
		root, err := parseXML(item.data)
		if err != nil {
			return nil
		}
		if root.name == (xml.Name{Space: customXMLStoreNS, Local: "datastoreItem"}) {
			idx.stores[strings.ToUpper(attribute(root, customXMLStoreNS, "itemID"))]++
		}
		if !idx.countControlBindingOwners(root) {
			return nil
		}
	}
	return idx
}

func (idx *bindingPartIndex) countControlBindingOwners(n *node) bool {
	if n.is("sdtPr") && n.parent != nil && n.parent.is("sdt") {
		for _, property := range n.children {
			if property.is("id") {
				if id, err := strconv.ParseInt(property.attr("val"), 10, 32); err == nil {
					idx.controlIDs[id]++
				}
			}
		}
	}
	if n.name.Local == "dataBinding" {
		var id string
		for _, attr := range n.attrs {
			if attr.Name.Local == "storeItemID" {
				if id != "" || !bindingUUID.MatchString(attr.Value) {
					return false
				}
				id = attr.Value
			}
		}
		if id == "" {
			return false
		}
		idx.owners[strings.ToUpper(id)]++
	}
	for _, child := range n.children {
		if !idx.countControlBindingOwners(child) {
			return false
		}
	}
	return true
}

func (p *documentPackage) boundControlLeaves(targets map[string]target) map[string]boundControlLeaf {
	if p.protection != "" || !bytes.Contains(p.document, []byte("dataBinding")) {
		return nil
	}
	eligible := make(map[string]target)
	var ranges map[*node]bool
	for id, t := range targets {
		if t.kind != "bound_control_text" {
			continue
		}
		if ranges == nil {
			var valid bool
			ranges, valid = contentControlRanges(t.paragraph.parent)
			if !valid {
				return nil
			}
		}
		if !ranges[t.paragraph] {
			eligible[id] = t
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	idx := p.bindingParts()
	if idx == nil {
		return nil
	}
	types, err := readPrintContentTypes(p.partData("[Content_Types].xml", nil))
	if err != nil {
		return nil
	}
	// A writable store must be owned by the main document and have one
	// properties part with a globally unambiguous storage GUID.
	stores := make(map[string]string)
	for propertiesPath, refs := range idx.incoming {
		if len(refs) != 1 || refs[0].kind != officeRelNS+"/customXmlProps" ||
			types.overrides[propertiesPath] != customXMLPropertiesType {
			continue
		}
		name := strings.ToLower(refs[0].from)
		parents := idx.incoming[name]
		if idx.names[name] != refs[0].from || idx.props[name] != 1 || len(parents) != 1 || parents[0] != (controlStoreRelation{"word/document.xml", officeRelNS + "/customXml"}) {
			continue
		}
		if path.Dir(name) != "customxml" || path.Ext(name) != ".xml" || path.Dir(propertiesPath) != "customxml" ||
			path.Ext(propertiesPath) != ".xml" || name == propertiesPath {
			continue
		}
		mediaType := types.overrides[name]
		if mediaType == "" {
			mediaType = types.defaults["xml"]
		}
		if mediaType != "application/xml" && mediaType != "text/xml" {
			continue
		}
		props, err := parseXML(idx.parts[propertiesPath])
		if err != nil || props.name != (xml.Name{Space: customXMLStoreNS, Local: "datastoreItem"}) ||
			strings.TrimSpace(props.text.String()) != "" || len(props.children) > 1 {
			continue
		}
		if len(props.children) == 1 {
			refs := props.children[0]
			if refs.name != (xml.Name{Space: customXMLStoreNS, Local: "schemaRefs"}) ||
				len(refs.children) != 0 || !onlyNamespaceAttributes(refs) || strings.TrimSpace(refs.text.String()) != "" {
				continue
			}
		}
		guid := strings.ToUpper(attribute(props, customXMLStoreNS, "itemID"))
		if bindingUUID.MatchString(guid) && idx.stores[guid] == 1 && idx.owners[guid] == 1 {
			// serializeParts writes by the exact part name, not its OPC key.
			stores[guid] = refs[0].from
		}
	}
	result := make(map[string]boundControlLeaf)
	for id, t := range eligible {
		props := t.node.child("sdtPr")
		controlID, err := strconv.ParseInt(props.child("id").attr("val"), 10, 32)
		if err != nil || idx.controlIDs[controlID] != 1 {
			continue
		}
		binding := props.child("dataBinding")
		name := stores[strings.ToUpper(binding.attr("storeItemID"))]
		raw := idx.parts[strings.ToLower(name)]
		if len(raw) == 0 {
			continue
		}
		root, err := parseXML(raw)
		if err != nil {
			continue
		}
		leaf := boundElement(root, bindingElementNames(binding))
		if leaf == nil || len(leaf.children) != 0 || leaf.endStart < leaf.inner ||
			!onlyNamespaceAttributes(leaf) || bytes.Contains(raw[leaf.inner:leaf.endStart], []byte("<")) ||
			leaf.text.String() != t.text {
			continue
		}
		result[id] = boundControlLeaf{part: name, raw: raw, node: leaf}
	}
	return result
}

func (leaf boundControlLeaf) update(text string) ([]byte, error) {
	k := leaf.node
	encoded := escapeText(text)
	size := len(leaf.raw) - (k.endStart - k.inner) + len(encoded)
	if size > maxPartBytes {
		return nil, fmt.Errorf("DOCX bound XML part exceeds 16 MiB limit")
	}
	out := make([]byte, 0, size)
	out = append(out, leaf.raw[:k.inner]...)
	out = append(out, encoded...)
	return append(out, leaf.raw[k.endStart:]...), nil
}

func (p *documentPackage) projectBoundControlEdits(blocks []Block, targets map[string]target) {
	leaves := p.boundControlLeaves(targets)
	if len(leaves) == 0 {
		return
	}
	for _, block := range blocks {
		if block.Paragraph == nil {
			continue
		}
		for _, run := range block.Paragraph.Runs {
			if _, available := leaves[run.ID]; available && run.Object != nil {
				run.Object.Editable, run.Object.BoundControl = true, true
			}
		}
	}
}
