package ppt

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"strings"
)

const (
	maxArchiveParts = 10_000
	maxArchiveBytes = 512 << 20
	maxPartBytes    = 256 << 20
	maxManifestSize = 4 << 20

	relationshipsNamespace  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	presentationContentType = "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"
	slideContentType        = "application/vnd.openxmlformats-officedocument.presentationml.slide+xml"
)

type relationship struct {
	ID         string `xml:"Id,attr"`
	Type       string `xml:"Type,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

type relationshipList struct {
	XMLName xml.Name       `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationships"`
	Items   []relationship `xml:"Relationship"`
}

type contentTypes struct {
	XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
	Overrides []struct {
		Name string `xml:"PartName,attr"`
		Type string `xml:"ContentType,attr"`
	} `xml:"Override"`
}

type presentation struct {
	XMLName xml.Name `xml:"http://schemas.openxmlformats.org/presentationml/2006/main presentation"`
	Slides  []struct {
		RelationshipID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sldIdLst>sldId"`
}

func validateOutput(filename string) error {
	info, err := os.Lstat(filename)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return errors.New("출력은 100 MiB 이하의 일반 PPTX 파일이어야 합니다")
	}
	archive, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer archive.Close()
	if len(archive.File) > maxArchiveParts {
		return errors.New("PPTX 내부 항목이 너무 많습니다")
	}
	members := make(map[string]*zip.File, len(archive.File))
	var expanded uint64
	for _, member := range archive.File {
		name := strings.TrimSuffix(member.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.Contains(name, "\\") || members[name] != nil {
			return errors.New("PPTX 내부 항목 경로가 잘못되었습니다")
		}
		if member.UncompressedSize64 > maxPartBytes || expanded+member.UncompressedSize64 > maxArchiveBytes {
			return errors.New("PPTX 압축 해제 크기 제한을 초과합니다")
		}
		expanded += member.UncompressedSize64
		members[name] = member
		if member.FileInfo().IsDir() {
			continue
		}
		if !member.Mode().IsRegular() {
			return errors.New("PPTX 내부에 일반 파일이 아닌 항목이 있습니다")
		}
		if err := verifyZipMember(member); err != nil {
			return fmt.Errorf("PPTX 내부 항목 손상: %w", err)
		}
	}
	return validatePresentation(members)
}

func verifyZipMember(member *zip.File) error {
	reader, err := member.Open()
	if err != nil {
		return err
	}
	_, readErr := io.Copy(io.Discard, reader)
	return errors.Join(readErr, reader.Close())
}

func validatePresentation(members map[string]*zip.File) error {
	var types contentTypes
	if err := readManifest(members["[Content_Types].xml"], &types); err != nil {
		return fmt.Errorf("PPTX 콘텐츠 유형 읽기: %w", err)
	}
	partTypes := make(map[string]string, len(types.Overrides))
	for _, override := range types.Overrides {
		partTypes[override.Name] = override.Type
	}

	var rootRels relationshipList
	if err := readManifest(members["_rels/.rels"], &rootRels); err != nil {
		return fmt.Errorf("PPTX 패키지 관계 읽기: %w", err)
	}
	const presentationPath = "ppt/presentation.xml"
	hasPresentation := false
	for _, relation := range rootRels.Items {
		if relation.Type == relationshipsNamespace+"officeDocument" && relationshipTarget("", relation) == presentationPath {
			hasPresentation = true
			break
		}
	}
	if !hasPresentation || partTypes["/"+presentationPath] != presentationContentType {
		return errors.New("PPTX 프레젠테이션 항목이 없습니다")
	}

	var deck presentation
	if err := readManifest(members[presentationPath], &deck); err != nil {
		return fmt.Errorf("PPTX 프레젠테이션 읽기: %w", err)
	}
	var slideRels relationshipList
	if err := readManifest(members["ppt/_rels/presentation.xml.rels"], &slideRels); err != nil {
		return fmt.Errorf("PPTX 슬라이드 관계 읽기: %w", err)
	}
	slides := make(map[string]string, len(slideRels.Items))
	for _, relation := range slideRels.Items {
		if relation.Type == relationshipsNamespace+"slide" {
			slides[relation.ID] = relationshipTarget("ppt", relation)
		}
	}
	for _, slide := range deck.Slides {
		target := slides[slide.RelationshipID]
		if target == "" || members[target] == nil || !members[target].Mode().IsRegular() ||
			partTypes["/"+target] != slideContentType {
			return errors.New("PPTX 슬라이드 항목을 찾을 수 없습니다")
		}
		if err := validateSlide(members[target]); err != nil {
			return fmt.Errorf("PPTX 슬라이드 읽기: %w", err)
		}
	}
	return nil
}

func validateSlide(member *zip.File) error {
	reader, err := member.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	var slide struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/presentationml/2006/main sld"`
	}
	return xml.NewDecoder(reader).Decode(&slide)
}

func relationshipTarget(base string, relation relationship) string {
	if relation.TargetMode != "" && relation.TargetMode != "Internal" {
		return ""
	}
	target, err := url.Parse(relation.Target)
	if err != nil || target.Scheme != "" || target.Host != "" || target.Fragment != "" || target.RawQuery != "" {
		return ""
	}
	if strings.HasPrefix(target.Path, "/") {
		return path.Clean(strings.TrimPrefix(target.Path, "/"))
	}
	return path.Join(base, target.Path)
}

func readManifest(member *zip.File, destination any) error {
	if member == nil || !member.Mode().IsRegular() || member.UncompressedSize64 > maxManifestSize {
		return errors.New("PPTX 메타데이터가 없거나 크기 제한을 초과합니다")
	}
	reader, err := member.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	return xml.Unmarshal(data, destination)
}
