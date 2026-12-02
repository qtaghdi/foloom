package pptx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"slices"
	"strings"
)

const maxPPTXPictureBytes = 512 << 10
const maxPPTXPicturePixels = 12_000_000
const authoredRelationshipPrefix = "rIdFoloomImage"
const authoredImagePrefix = "foloom-image-"

func pictureChild(nodes []xml.Name) bool {
	return samePath(nodes, presentationNS, "nvPicPr") ||
		samePath(nodes, presentationNS, "nvPicPr", presentationNS, "cNvPicPr") ||
		samePath(nodes, presentationNS, "nvPicPr", presentationNS, "cNvPicPr", drawingNS, "picLocks") ||
		samePath(nodes, presentationNS, "nvPicPr", presentationNS, "nvPr") ||
		samePath(nodes, presentationNS, "blipFill") ||
		samePath(nodes, presentationNS, "blipFill", drawingNS, "srcRect") ||
		samePath(nodes, presentationNS, "blipFill", drawingNS, "stretch") ||
		samePath(nodes, presentationNS, "blipFill", drawingNS, "stretch", drawingNS, "fillRect")
}

func pictureConfig(raw []byte, maxBytes int) (image.Config, string, error) {
	if len(raw) == 0 || len(raw) > maxBytes {
		return image.Config{}, "", fmt.Errorf("PPTX 그림 크기 한도를 확인하세요")
	}
	config, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || kind != "png" && kind != "jpeg" || config.Width < 1 || config.Height < 1 ||
		config.Width > 8192 || config.Height > 8192 || int64(config.Width)*int64(config.Height) > maxPPTXPicturePixels {
		return image.Config{}, "", fmt.Errorf("지원하는 PNG 또는 JPEG 그림과 픽셀 크기를 확인하세요")
	}
	return config, kind, nil
}

func addEmbeddedPicture(archive *zip.Reader, slide string, body []byte, tree authoringTree, addition ObjectAddition) ([]byte, error) {
	if tree.next == 0 || !validGeometry(addition.Geometry) || !validText(addition.Name) || len(addition.Name) > 512 ||
		addition.Style != nil || addition.Text != "" || len(addition.Base64) > base64.StdEncoding.EncodedLen(maxPPTXPictureBytes) {
		return nil, fmt.Errorf("그림 이름, 위치, 크기 또는 파일을 확인하세요")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(addition.Base64)
	if err != nil {
		return nil, fmt.Errorf("PPTX 그림 데이터가 잘못되었습니다")
	}
	config, kind, err := pictureConfig(raw, maxPPTXPictureBytes)
	if err != nil {
		return nil, err
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return nil, fmt.Errorf("완전한 PNG 또는 JPEG 그림을 선택하세요")
	}
	g := addition.Geometry
	multiplier := min(g.CX/int64(config.Width), g.CY/int64(config.Height))
	if multiplier < 1 {
		return nil, fmt.Errorf("그림이 들어갈 위치와 크기를 확인하세요")
	}
	g.CX, g.CY = int64(config.Width)*multiplier, int64(config.Height)*multiplier

	parts := make(map[string]*zip.File, len(archive.File))
	used := make(map[string]bool, len(archive.File))
	for _, member := range archive.File {
		parts[member.Name] = member
		used[strings.ToLower(member.Name)] = true
	}
	relName := partRelationshipsName(slide)
	rels, err := readRelationships(parts[relName])
	if err != nil {
		return nil, err
	}
	relData, err := readPart(parts[relName], 1<<20)
	if err != nil {
		return nil, err
	}
	types, err := readPart(parts[contentTypeFile], 1<<20)
	if err != nil {
		return nil, err
	}
	for index := 1; index <= len(parts)+len(rels)+1; index++ {
		basename := fmt.Sprintf("%s%d.%s", authoredImagePrefix, index, kind)
		partName, related := path.Join(path.Dir(slide), basename), fmt.Sprintf("%s%d", authoredRelationshipPrefix, index)
		if used[strings.ToLower(partName)] || slices.ContainsFunc(rels, func(rel relationship) bool { return rel.ID == related }) {
			continue
		}
		relation := fmt.Sprintf(`<Relationship xmlns="%s" Id="%s" Type="%s/image" Target="%s"/>`, packageRelNS, related, officeRelNS, basename)
		updatedRels, err := appendKnownChild(relData, xml.Name{Space: packageRelNS, Local: "Relationships"}, relation)
		if err != nil {
			return nil, err
		}
		content := fmt.Sprintf(`<Override xmlns="%s" PartName="/%s" ContentType="image/%s"/>`, contentTypeNS, escapedXML(partName), kind)
		existing, _, err := locateStructureChildren(types, xml.Name{Space: contentTypeNS, Local: "Types"}, func(item xml.StartElement) bool {
			return item.Name == (xml.Name{Space: contentTypeNS, Local: "Override"}) &&
				strings.EqualFold(unqualifiedAttr(item, "PartName"), "/"+partName)
		})
		if err != nil {
			return nil, err
		}
		if len(existing) != 0 {
			continue
		}
		updatedTypes, err := appendKnownChild(types, xml.Name{Space: contentTypeNS, Local: "Types"}, content)
		if err != nil {
			return nil, err
		}
		name := addition.Name
		if name == "" {
			name = fmt.Sprintf("Picture %d", tree.next)
		}
		markup := fmt.Sprintf(`<p:pic xmlns:p="%s" xmlns:a="%s" xmlns:r="%s"><p:nvPicPr><p:cNvPr id="%d" name="%s"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
			presentationNS, drawingNS, officeRelNS, tree.next, escapedXML(name), related, g.X, g.Y, g.CX, g.CY)
		return writeStructureParts(archive, structureParts{
			changes: map[string][]byte{
				slide:           replaceStructureRange(body, tree.insert, tree.insert, markup),
				relName:         updatedRels,
				contentTypeFile: updatedTypes,
			},
			added: []structurePart{{name: partName, content: raw}},
		})
	}
	return nil, fmt.Errorf("새 PPTX 그림 구성 파일을 할당할 수 없습니다")
}

func appendKnownChild(data []byte, root xml.Name, child string) ([]byte, error) {
	_, closeAt, err := locateStructureChildren(data, root, nil)
	if err != nil {
		return nil, err
	}
	if closeAt < 0 || closeAt+2 > len(data) || !bytes.Equal(data[closeAt:closeAt+2], []byte("</")) {
		return nil, fmt.Errorf("PPTX 구성 XML의 닫는 태그를 확인할 수 없습니다")
	}
	return replaceStructureRange(data, closeAt, closeAt, child), nil
}

func deleteEmbeddedPicture(archive *zip.Reader, slide string, body []byte, member canvasMember) ([]byte, error) {
	nextSlide := replaceStructureRange(body, member.span.start, member.span.end, "")
	plan := structureParts{changes: map[string][]byte{slide: nextSlide}}
	// Unlink only a Foloom-style internal image relation after confirming the
	// removed picture was its last use on this slide.
	if !strings.HasPrefix(member.embedID, authoredRelationshipPrefix) || referencesLocalRelationship(nextSlide, member.embedID) {
		return writeStructureParts(archive, plan)
	}
	parts := make(map[string]*zip.File, len(archive.File))
	for _, part := range archive.File {
		parts[part.Name] = part
	}
	relName := partRelationshipsName(slide)
	rels, err := readRelationships(parts[relName])
	if err != nil {
		return nil, err
	}
	match := slices.IndexFunc(rels, func(rel relationship) bool { return rel.ID == member.embedID && rel.Type == officeRelNS+"/image" })
	if match < 0 || !strings.HasPrefix(rels[match].Target, authoredImagePrefix) || path.Base(rels[match].Target) != rels[match].Target {
		return writeStructureParts(archive, plan)
	}
	target, err := relationshipTarget(path.Dir(slide), rels[match])
	if err != nil {
		return nil, err
	}
	relData, err := readPart(parts[relName], 1<<20)
	if err != nil {
		return nil, err
	}
	spans, _, err := locateStructureChildren(relData, xml.Name{Space: packageRelNS, Local: "Relationships"}, func(item xml.StartElement) bool {
		return item.Name == (xml.Name{Space: packageRelNS, Local: "Relationship"}) && unqualifiedAttr(item, "Id") == member.embedID
	})
	if err != nil || len(spans) != 1 {
		return nil, fmt.Errorf("PPTX 그림 관계를 확인할 수 없습니다")
	}
	plan.changes[relName] = replaceStructureRange(relData, spans[0].start, spans[0].end, "")
	references, err := structureReferences(parts)
	// Unknown package relationships may still use the asset. Preserve the part.
	if err != nil || len(references[strings.ToLower(target)]) != 1 {
		return writeStructureParts(archive, plan)
	}
	types, err := readPart(parts[contentTypeFile], 1<<20)
	if err != nil {
		return nil, err
	}
	declarations, _, err := locateStructureChildren(types, xml.Name{Space: contentTypeNS, Local: "Types"}, func(item xml.StartElement) bool {
		return item.Name == (xml.Name{Space: contentTypeNS, Local: "Override"}) && unqualifiedAttr(item, "PartName") == "/"+target
	})
	if err != nil {
		return nil, err
	}
	if len(declarations) == 1 {
		plan.changes[contentTypeFile] = replaceStructureRange(types, declarations[0].start, declarations[0].end, "")
		plan.removed = map[string]bool{target: true}
	}
	return writeStructureParts(archive, plan)
}

func referencesLocalRelationship(data []byte, relationship string) bool {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return false
		}
		if err != nil {
			return true
		}
		if element, ok := token.(xml.StartElement); ok {
			for _, attribute := range element.Attr {
				if attribute.Value == relationship {
					return true
				}
			}
		}
	}
}
