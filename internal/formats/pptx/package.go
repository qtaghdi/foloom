package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxFileSize    = 32 << 20
	presentationNS = "http://schemas.openxmlformats.org/presentationml/2006/main"
	drawingNS      = "http://schemas.openxmlformats.org/drawingml/2006/main"
	officeRelNS    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	partType       = "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"
)

type Slide struct {
	Number            int           `json:"number"`
	Runs              []string      `json:"runs"`
	Objects           []Object      `json:"objects"`
	GroupedObjects    []Object      `json:"groupedObjects,omitempty"`
	Layout            int           `json:"layout,omitempty"`
	CompatibleLayouts []int         `json:"compatibleLayouts,omitempty"`
	CanChangeLayout   bool          `json:"canChangeLayout,omitempty"`
	Notes             *SpeakerNotes `json:"notes,omitempty"`
	Background        string        `json:"background,omitempty"`
}
type textRun struct {
	start, end int
	text       string
	raw        bool
}
type slidePart struct {
	name              string
	runs              []textRun
	objects           []objectPart
	groupedObjects    []objectPart
	layoutID          int
	canChangeLayout   bool
	compatibleLayouts []int
	notes             notesPart
	background        string
}

type packageMetadata struct {
	signed  bool
	size    SlideSize
	layouts []registeredLayout
}

func readPackage(data []byte) (*zip.Reader, []slidePart, packageMetadata, error) {
	if len(data) > MaxFileSize {
		return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 파일 한도를 초과했습니다")
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 패키지를 열 수 없습니다: %w", err)
	}
	if len(reader.File) > 4000 {
		return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 구성 파일 수 한도를 초과했습니다")
	}
	parts := make(map[string]*zip.File, len(reader.File))
	var total uint64
	var signed bool
	for _, file := range reader.File {
		name := strings.TrimSuffix(file.Name, "/")
		if name == "." || !validName(name) || parts[file.Name] != nil || file.Flags&1 != 0 ||
			(file.Mode().Type() != 0 && !file.FileInfo().IsDir()) {
			return nil, nil, packageMetadata{}, fmt.Errorf("지원하지 않는 PPTX 구성 파일입니다")
		}
		if file.UncompressedSize64 > 32<<20 {
			return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 구성 파일 크기 한도를 초과했습니다")
		}
		total += file.UncompressedSize64
		if total > 128<<20 {
			return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 압축 해제 한도를 초과했습니다")
		}
		parts[file.Name] = file
		signed = signed || strings.HasPrefix(strings.ToLower(name), "_xmlsignatures/")
	}
	rels, err := readRelationships(parts["_rels/.rels"])
	if err != nil {
		return nil, nil, packageMetadata{}, err
	}
	for _, rel := range rels {
		signed = signed || rel.Type == "http://schemas.openxmlformats.org/package/2006/relationships/digital-signature/origin"
	}
	main, err := presentationPart(parts, rels)
	if err != nil {
		return nil, nil, packageMetadata{}, err
	}
	names, size, err := resolveSlides(parts, main)
	if err != nil {
		return nil, nil, packageMetadata{}, err
	}
	layouts := loadRegisteredLayouts(parts, main)
	hasInheritedBackground := slices.ContainsFunc(layouts, func(layout registeredLayout) bool {
		return layout.background.color != "" || layout.background.scheme != "" && len(layout.colors) != 0
	})
	remainingLayoutRels := uint64(8 << 20)
	slides := make([]slidePart, 0, len(names))
	var count, textSize int
	for _, name := range names {
		data, err := readPart(parts[name], 4<<20)
		if err != nil {
			return nil, nil, packageMetadata{}, err
		}
		runs, err := scanSlide(data)
		if err != nil {
			return nil, nil, packageMetadata{}, err
		}
		count += len(runs)
		for _, run := range runs {
			textSize += len(run.text)
		}
		if count > 12000 || textSize > 2<<20 {
			return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 텍스트 한도를 초과했습니다")
		}
		objects, err := scanSlideObjects(data)
		if err != nil {
			return nil, nil, packageMetadata{}, err
		}
		tree, err := inspectAuthoringTree(data)
		if err != nil {
			return nil, nil, packageMetadata{}, err
		}
		tree.attach(objects)
		tree.attachPreview(objects, runs)
		var groupedObjects []objectPart
		if tree.hasGroups {
			var movableGroups []objectPart
			groupedObjects, movableGroups, err = scanGroupedPreviews(data, runs)
			if err != nil {
				return nil, nil, packageMetadata{}, err
			}
			objects = append(objects, movableGroups...)
		}
		count += len(objects) + len(groupedObjects)
		if count > 12000 {
			return nil, nil, packageMetadata{}, fmt.Errorf("PPTX 개체 한도를 초과했습니다")
		}
		background := slideBackground(data)
		slide := slidePart{name: name, runs: runs, objects: objects, groupedObjects: groupedObjects, background: background.color}
		editableLayout := !signed && len(layouts) > 1 && !tree.layoutBlocked
		var placeholders []slidePlaceholder
		if editableLayout && tree.hasPlaceholders {
			var supported bool
			placeholders, supported = readSlidePlaceholders(data, "sld")
			editableLayout = supported
		}
		inheritBackground := hasInheritedBackground && !background.defined
		resolveScheme := len(layouts) > 0 && background.scheme != "" && background.masterMapping
		if editableLayout || inheritBackground || resolveScheme {
			readSlideLayout(parts, layouts, &slide, &remainingLayoutRels, editableLayout, background, placeholders)
		}
		slides = append(slides, slide)
	}
	attachSpeakerNotes(parts, slides)
	return reader, slides, packageMetadata{signed: signed, size: size, layouts: layouts}, nil
}

func validName(name string) bool {
	return name != "" && !strings.HasPrefix(name, "/") && name != ".." && !strings.HasPrefix(name, "../") &&
		path.Clean(name) == name && !strings.ContainsAny(name, "\\:\x00")
}

func readPart(file *zip.File, limit int64) ([]byte, error) {
	if file == nil || file.FileInfo().IsDir() || file.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("필요한 PPTX 구성 파일이 없거나 크기 한도를 초과했습니다")
	}
	stream, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("PPTX 구성 파일 크기 한도를 초과했습니다")
	}
	return data, err
}

type relationship struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
	Mode   string `xml:"TargetMode,attr"`
}
type relationships struct {
	XMLName xml.Name       `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationships"`
	Items   []relationship `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationship"`
}

func relationshipTarget(base string, rel relationship) (string, error) {
	if (rel.Mode != "" && rel.Mode != "Internal") || rel.Target == "" || strings.ContainsAny(rel.Target, "\\:%?#\x00") {
		return "", fmt.Errorf("지원하지 않는 PPTX 구성 파일 관계입니다")
	}
	var name string
	if strings.HasPrefix(rel.Target, "/") {
		name = path.Clean(strings.TrimPrefix(rel.Target, "/"))
	} else {
		name = path.Join(base, rel.Target)
	}
	if !validName(name) {
		return "", fmt.Errorf("잘못된 PPTX 구성 파일 경로입니다")
	}
	return name, nil
}

func readRelationships(file *zip.File) ([]relationship, error) {
	data, err := readPart(file, 1<<20)
	if err != nil {
		return nil, err
	}
	var parsed relationships
	if err := xml.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for _, rel := range parsed.Items {
		if rel.ID == "" || seen[rel.ID] {
			return nil, fmt.Errorf("잘못된 PPTX 구성 파일 관계 ID입니다")
		}
		seen[rel.ID] = true
	}
	return parsed.Items, nil
}

func presentationPart(parts map[string]*zip.File, rels []relationship) (string, error) {
	var err error
	var name string
	for _, rel := range rels {
		if rel.Type != officeRelNS+"/officeDocument" {
			continue
		}
		if name != "" {
			return "", fmt.Errorf("프레젠테이션 구성 파일이 여러 개입니다")
		}
		name, err = relationshipTarget("", rel)
		if err != nil {
			return "", err
		}
	}
	data, err := readPart(parts["[Content_Types].xml"], 1<<20)
	if err != nil {
		return "", err
	}
	var types struct {
		XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Overrides []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"http://schemas.openxmlformats.org/package/2006/content-types Override"`
	}
	if err := xml.Unmarshal(data, &types); err != nil {
		return "", err
	}
	for _, item := range types.Overrides {
		if name != "" && item.Name == "/"+name && item.Type == partType {
			return name, nil
		}
	}
	return "", fmt.Errorf("일반 PPTX 프레젠테이션만 열 수 있습니다")
}

func resolveSlides(parts map[string]*zip.File, main string) ([]string, SlideSize, error) {
	data, err := readPart(parts[main], 2<<20)
	if err != nil {
		return nil, SlideSize{}, err
	}
	var presentation struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/presentationml/2006/main presentation"`
		Sizes   []struct {
			Width  string `xml:"cx,attr"`
			Height string `xml:"cy,attr"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldSz"`
		SlideLists []struct {
			Slides []struct {
				Rel string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
			} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldId"`
		} `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sldIdLst"`
	}
	if err := xml.Unmarshal(data, &presentation); err != nil {
		return nil, SlideSize{}, err
	}
	var size SlideSize
	if len(presentation.Sizes) == 1 {
		width, widthErr := strconv.ParseInt(presentation.Sizes[0].Width, 10, 32)
		height, heightErr := strconv.ParseInt(presentation.Sizes[0].Height, 10, 32)
		if widthErr == nil && heightErr == nil && width > 0 && height > 0 {
			size = SlideSize{WidthEMU: int32(width), HeightEMU: int32(height)}
		}
	}
	if len(presentation.SlideLists) == 0 {
		return nil, size, nil
	}
	if len(presentation.SlideLists) != 1 || len(presentation.SlideLists[0].Slides) > 300 {
		return nil, SlideSize{}, fmt.Errorf("지원하는 슬라이드 목록 한도를 초과했습니다")
	}
	rels, err := readRelationships(parts[path.Join(path.Dir(main), "_rels", path.Base(main)+".rels")])
	if err != nil {
		return nil, SlideSize{}, err
	}
	names := make(map[string]string)
	for _, rel := range rels {
		if rel.Type != officeRelNS+"/slide" {
			continue
		}
		name, err := relationshipTarget(path.Dir(main), rel)
		if err != nil {
			return nil, SlideSize{}, err
		}
		names[rel.ID] = name
	}
	seen := make(map[string]bool)
	slides := make([]string, 0, len(presentation.SlideLists[0].Slides))
	for _, entry := range presentation.SlideLists[0].Slides {
		name := names[entry.Rel]
		if name == "" || seen[name] || parts[name] == nil {
			return nil, SlideSize{}, fmt.Errorf("슬라이드 관계를 확인할 수 없습니다")
		}
		seen[name] = true
		slides = append(slides, name)
	}
	return slides, size, nil
}

func scanSlide(data []byte) ([]textRun, error) {
	return scanCanvasText(data, "sld")
}

func scanCanvasText(data []byte, root string) ([]textRun, error) {
	expected := []xml.Name{
		{Space: presentationNS, Local: "sp"}, {Space: presentationNS, Local: "txBody"},
		{Space: drawingNS, Local: "p"}, {Space: drawingNS, Local: "r"}, {Space: drawingNS, Local: "t"},
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	var runs []textRun
	var current *textRun
	var skipText bool
	var value strings.Builder
	var rootSeen bool
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch item := token.(type) {
		case xml.StartElement:
			if len(stack) == 0 {
				if rootSeen || item.Name != (xml.Name{Space: presentationNS, Local: root}) {
					return nil, fmt.Errorf("잘못된 PPTX 슬라이드입니다")
				}
				rootSeen = true
			}
			if current != nil || len(stack) >= 128 {
				return nil, fmt.Errorf("지원하지 않는 슬라이드 텍스트 구조입니다")
			}
			stack = append(stack, item.Name)
			if len(stack) > len(expected) &&
				slices.Equal(stack[len(stack)-len(expected):], expected) &&
				slices.Contains(stack, xml.Name{Space: presentationNS, Local: "spTree"}) &&
				!slices.Contains(stack, xml.Name{Space: "http://schemas.openxmlformats.org/markup-compatibility/2006", Local: "AlternateContent"}) {
				end := int(decoder.InputOffset())
				// Empty self-closing items have no inner range to replace.
				if end-start > 2 && data[end-2] != '/' {
					current = &textRun{start: end}
					skipText = false
					value.Reset()
				}
			}
		case xml.CharData:
			if current != nil {
				value.Write(item)
			}
		case xml.Comment, xml.ProcInst, xml.Directive:
			skipText = skipText || current != nil
		case xml.EndElement:
			if current != nil {
				current.end, current.text = start, value.String()
				if !skipText {
					runs = append(runs, *current)
				}
				current = nil
			}
			stack = stack[:len(stack)-1]
		}
	}
	if !rootSeen {
		return nil, fmt.Errorf("슬라이드 XML이 비어 있습니다")
	}
	return runs, nil
}
