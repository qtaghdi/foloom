package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"

	"github.com/qtaghdi/foloom/internal/localoffice"
)

const (
	officeVMLNS         = "urn:schemas-microsoft-com:office:office"
	vmlNS               = "urn:schemas-microsoft-com:vml"
	maxEmbeddedDocument = 2 << 20
)

type EmbeddedPreview struct {
	Kind    string `json:"kind"`
	Program string `json:"program,omitempty"`
	Name    string `json:"name,omitempty"`
	Format  string `json:"format,omitempty"`
	Raster  bool   `json:"raster,omitempty"`
}

type EmbeddedDownload struct {
	Data []byte
	Name string
	MIME string
}

type embeddedFormat struct{ kind, mime, main, mainType string }

var embeddedFormats = map[string]embeddedFormat{
	".docx": {"docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"},
	".xlsx": {"xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xl/workbook.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"},
	".pptx": {"pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation", "ppt/presentation.xml", "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"},
}

func boundedEmbeddedDocument(name string, raw []byte) (embeddedFormat, bool) {
	format, ok := embeddedFormats[strings.ToLower(path.Ext(name))]
	if !ok || len(name) > 128 || strings.IndexFunc(name, unicode.IsControl) >= 0 || len(raw) == 0 || len(raw) > maxEmbeddedDocument {
		return format, false
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(archive.File) > 512 {
		return format, false
	}
	parts := make(map[string]*zip.File, len(archive.File))
	var expanded uint64
	for _, part := range archive.File {
		name := part.Name
		key := strings.ToLower(name)
		if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") ||
			path.Clean(name) != name || strings.ContainsAny(name, "\\:%\x00") || parts[key] != nil || part.Flags&1 != 0 ||
			!part.Mode().IsRegular() || part.UncompressedSize64 > 16<<20-expanded || strings.HasPrefix(key, "_xmlsignatures/") {
			return format, false
		}
		expanded += part.UncompressedSize64
		parts[key] = part
	}
	if parts[format.main] == nil || parts[format.main].Name != format.main || localoffice.ValidateStaticPackage(archive) != nil {
		return format, false
	}
	types := chartWorkbookXML(parts["[content_types].xml"])
	rels := chartWorkbookXML(parts["_rels/.rels"])
	if types == nil || types.name.Space != "http://schemas.openxmlformats.org/package/2006/content-types" || types.name.Local != "Types" ||
		rels == nil || rels.name.Space != packageRelNS || rels.name.Local != "Relationships" {
		return format, false
	}
	mainTypes, mainLinks := 0, 0
	for _, entry := range types.children {
		kind := attribute(entry, "", "ContentType")
		if strings.Contains(strings.ToLower(kind), "macroenabled") {
			return format, false
		}
		if entry.name.Space == types.name.Space && entry.name.Local == "Override" && attribute(entry, "", "PartName") == "/"+format.main {
			if kind != format.mainType {
				return format, false
			}
			mainTypes++
		}
	}
	for _, entry := range rels.children {
		if entry.name.Space == packageRelNS && entry.name.Local == "Relationship" && attribute(entry, "", "Type") == officeRelNS+"/officeDocument" {
			if strings.TrimPrefix(attribute(entry, "", "Target"), "/") != format.main {
				return format, false
			}
			mainLinks++
		}
	}
	return format, mainTypes == 1 && mainLinks == 1
}

func embeddedObject(run *node) *node {
	if run == nil || countChild(run, "object") != 1 || len(run.children) != 1 && !(len(run.children) == 2 && run.child("rPr") != nil) {
		return nil
	}
	return run.child("object")
}

func embeddedObjectParts(object *node) (ole, image *node) {
	ole = uniqueChildNS(object, officeVMLNS, "OLEObject")
	if ole == nil {
		return nil, nil
	}
	shape := uniqueChildNS(object, vmlNS, "shape")
	if id := attribute(shape, "", "id"); id != "" && id == attribute(ole, "", "ShapeID") {
		image = uniqueChildNS(shape, vmlNS, "imagedata")
	}
	return ole, image
}

func (s *Session) projectEmbeddedObjects(blocks []Block, targets map[string]target) {
	s.embeddedDownloads = make(map[string]EmbeddedDownload)
	var relationships *node
	var images map[string]string
	count := 0
	project := func(paragraph *Paragraph) {
		for i := range paragraph.Runs {
			if count >= 64 {
				return
			}
			run := &paragraph.Runs[i]
			if run.Object == nil || run.Object.Kind != "embedded" {
				continue
			}
			object := embeddedObject(targets[run.ID].run)
			ole, image := embeddedObjectParts(object)
			if ole == nil {
				continue
			}
			count++
			preview := &EmbeddedPreview{Kind: "ole", Program: reviewText(attribute(ole, "", "ProgID"), 120)}
			run.Object.Embedded = preview
			if images == nil {
				images = s.pkg.picturePartMap()
				relationships, _ = parseXML(s.pkg.partData(documentRelationships, nil))
			}
			if raster := images[attribute(image, officeRelNS, "id")]; raster != "" {
				raw := s.pkg.partData(raster, nil)
				if _, kind, err := imageConfig(raw, maxImageReadBytes); err == nil {
					preview.Raster = true
					s.pictureAssets[run.ID] = pictureAsset{raw, "image/" + kind}
				}
			}
			kind := attribute(ole, "", "Type")
			if kind == "Link" {
				preview.Kind = "link"
			}
			if kind != "Embed" || relationships == nil {
				continue
			}
			id := attribute(ole, officeRelNS, "id")
			for _, rel := range relationships.children {
				if id == "" || rel.name.Space != packageRelNS || rel.name.Local != "Relationship" || attribute(rel, "", "Id") != id ||
					attribute(rel, "", "TargetMode") == "External" || attribute(rel, "", "Type") != officeRelNS+"/package" {
					continue
				}
				filename := resolveChartRelatedPart("word", attribute(rel, "", "Target"))
				if path.Dir(filename) != "word/embeddings" {
					break
				}
				name := path.Base(filename)
				raw := s.pkg.partData(filename, nil)
				if format, ok := boundedEmbeddedDocument(name, raw); ok {
					preview.Kind, preview.Name, preview.Format = "package", name, format.kind
					s.embeddedDownloads[run.ID] = EmbeddedDownload{Data: raw, Name: name, MIME: format.mime}
				}
				break
			}
		}
	}
	for i := range blocks {
		block := &blocks[i]
		if block.Paragraph != nil {
			project(block.Paragraph)
		}
		for r := range block.Rows {
			for c := range block.Rows[r].Cells {
				for p := range block.Rows[r].Cells[c].Paragraphs {
					project(&block.Rows[r].Cells[c].Paragraphs[p])
				}
			}
		}
	}
}

// EmbeddedDocument returns a copy of a validated package from the current revision.
func (s *Session) EmbeddedDocument(ctx context.Context, id string) (EmbeddedDownload, error) {
	if err := ctx.Err(); err != nil {
		return EmbeddedDownload{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.HasPrefix(id, s.id+":"+strconv.FormatUint(s.revision, 10)+":") {
		return EmbeddedDownload{}, fmt.Errorf("stale DOCX embedded document")
	}
	download, ok := s.embeddedDownloads[id]
	if !ok {
		return EmbeddedDownload{}, fmt.Errorf("DOCX embedded document unavailable")
	}
	if err := s.checkSource(); err != nil {
		return EmbeddedDownload{}, err
	}
	download.Data = bytes.Clone(download.Data)
	return download, nil
}
