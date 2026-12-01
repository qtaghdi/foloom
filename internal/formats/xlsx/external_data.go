package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

const externalDataFeature = "external data (read-only)"
const externalDataReadOnlyMessage = "workbooks with data connections, Power Query, or a data model are read-only"
const mashupNamespace = "http://schemas.microsoft.com/DataMashup"

var ErrExternalDataReadOnly = errors.New(externalDataReadOnlyMessage)

func hasAdvancedExternalData(archive *zip.Reader) bool {
	for _, part := range archive.File {
		name := strings.ToLower(part.Name)
		switch {
		case name == "xl/connections.xml", strings.HasPrefix(name, "xl/querytables/"),
			strings.HasPrefix(name, "xl/queries/"), strings.HasPrefix(name, "xl/model/"):
			return true
		case name == "[content_types].xml":
			if scanExternalDataXML(part, maxFeatureScanBytes, isExternalDataContentType) {
				return true
			}
		case strings.HasPrefix(name, "customxml/"), strings.HasPrefix(name, "xl/customxml/"):
			if strings.HasSuffix(name, ".xml") && scanExternalDataXML(part, 64<<10, func(start xml.StartElement) (detected, done bool) {
				return start.Name.Space == mashupNamespace, true
			}) {
				return true
			}
		}
	}
	return false
}

// Inspect declarations and the root element of custom XML only. Never read or
// run the data model, provider configuration, or binary query payload.
func scanExternalDataXML(part *zip.File, limit int64, inspect func(xml.StartElement) (detected, done bool)) bool {
	stream, err := part.Open()
	if err != nil {
		return true
	}
	defer stream.Close()
	reader := &io.LimitedReader{R: stream, N: limit}
	decoder := xml.NewDecoder(reader)
	for {
		token, err := decoder.Token()
		if err != nil {
			// An unreadable or truncated declaration cannot be classified safely.
			return err != io.EOF || reader.N == 0
		}
		if start, ok := token.(xml.StartElement); ok {
			if detected, done := inspect(start); detected || done {
				return detected
			}
		}
	}
}

func isExternalDataContentType(start xml.StartElement) (detected, done bool) {
	for _, attribute := range start.Attr {
		if attribute.Name.Local != "ContentType" {
			continue
		}
		switch strings.ToLower(attribute.Value) {
		case "application/vnd.openxmlformats-officedocument.spreadsheetml.connections+xml",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.querytable+xml",
			"application/vnd.openxmlformats-officedocument.model+data",
			"application/vnd.ms-excel.model+data":
			return true, true
		}
	}
	return false, false
}

func (s *Session) externalDataReadOnlyLocked() bool {
	for _, warning := range s.warnings {
		if warning.Feature == externalDataFeature {
			return true
		}
	}
	return false
}

func checkExternalDataHistoryTarget(content []byte) error {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return err
	}
	if hasAdvancedExternalData(archive) {
		return ErrExternalDataReadOnly
	}
	return nil
}
