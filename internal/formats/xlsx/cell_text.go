package xlsx

import (
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

var spreadsheetMLEscape = regexp.MustCompile(`_x[0-9a-fA-F]{4}_`)

func setWorkbookCellValue(file *excelize.File, sheet, cell string, value any) error {
	text, isText := value.(string)
	if !isText || !spreadsheetMLEscape.MatchString(text) {
		return file.SetCellValue(sheet, cell, value)
	}

	// SetCellStr measures its limit before serialization against the supplied
	// raw string. Apply that same limit to the user's text before adding markup.
	if len(text) > excelize.TotalCellChars {
		remaining := excelize.TotalCellChars
		for offset, r := range text {
			remaining -= utf16.RuneLen(r)
			if remaining < 0 {
				text = text[:offset]
				break
			}
		}
	}
	match := spreadsheetMLEscape.FindStringIndex(text)
	if match == nil {
		return file.SetCellStr(sheet, cell, text)
	}

	// Escape only the underscore that starts each token. Resume after that
	// underscore because one token's closing underscore can start the next.
	var encoded strings.Builder
	for match != nil {
		encoded.WriteString(text[:match[0]])
		encoded.WriteString("_x005F_")
		text = text[match[0]+1:]
		match = spreadsheetMLEscape.FindStringIndex(text)
	}
	encoded.WriteString(text)

	// Excelize v2.11's shared-string setter stores token-looking input as
	// already encoded. Write pre-encoded XML text through its inline setter
	// to avoid reusing an ambiguous shared item or truncating expanded text.
	return file.SetCellDefault(sheet, cell, encoded.String())
}
