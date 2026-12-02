package xlsx

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var calcCountSharedItems = regexp.MustCompile(`^(?:<n v="[^"]+"/>|<s v="[^"]+"/>|<m/>)+$`)
var calcCountSharedHeader = regexp.MustCompile(`^<sharedItems(?: [A-Za-z]+="[^"]*")+>$`)
var calcCountStringEscape = regexp.MustCompile(`_[xX][0-9a-fA-F]{4}_`)

func (item calcCountItem) canAppend() bool {
	switch item.kind {
	case "n":
		return true
	case "s":
		// An OOXML-style escape or control character can be interpreted as
		// a different member when the workbook is opened by another editor.
		return utf8.ValidString(item.text) && !calcCountStringEscape.MatchString(item.text) &&
			strings.IndexFunc(item.text, func(r rune) bool {
				return unicode.IsControl(r) || r == '\uFFFE' || r == '\uFFFF'
			}) < 0
	default:
		return false
	}
}

// Only the value field can grow. Keeping every old entry at its original
// index preserves the cached identity of unaffected records.
func patchCalcCountDictionary(data []byte, original, added []calcCountItem) ([]byte, error) {
	problem := fmt.Errorf("the imported Count dictionary cannot be extended in place")
	decoder := xml.NewDecoder(bytes.NewReader(data))
	field := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return nil, problem
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if element.Name.Local == "cacheField" {
			field++
		}
		if field != 3 || element.Name.Local != "sharedItems" {
			continue
		}
		headEnd := int(decoder.InputOffset())
		if err := decoder.Skip(); err != nil {
			return nil, problem
		}
		end := int(decoder.InputOffset())
		const closeTag = "</sharedItems>"
		bodyEnd := end - len(closeTag)
		if bodyEnd < headEnd || string(data[bodyEnd:end]) != closeTag ||
			!calcCountSharedItems.Match(data[headEnd:bodyEnd]) || !calcCountSharedHeader.Match(data[start:headEnd]) {
			return nil, problem
		}
		head, ok := calcCountDictionaryHeader(string(data[start:headEnd]), element.Attr, original, added)
		if !ok {
			return nil, problem
		}
		var newItems strings.Builder
		for _, item := range added {
			if item.kind == "n" {
				newItems.WriteString(`<n v="` + strconv.FormatFloat(item.number, 'g', -1, 64) + `"/>`)
				continue
			}
			newItems.WriteString(`<s v="`)
			if err := xml.EscapeText(&newItems, []byte(item.text)); err != nil {
				return nil, problem
			}
			newItems.WriteString(`"/>`)
		}
		return applyCalcSplices(data, []calcXMLSplice{
			{start, headEnd, head}, {bodyEnd, bodyEnd, newItems.String()},
		}), nil
	}
}

func calcCountDictionaryHeader(header string, attributes []xml.Attr, original, added []calcCountItem) (string, bool) {
	originalCount := strconv.Itoa(len(original))
	expected := map[string]string{"count": originalCount}
	minimum, maximum, allIntegers := math.Inf(1), math.Inf(-1), true
	hasText, hasBlank := false, false
	for _, item := range original {
		switch item.kind {
		case "s":
			if !item.canAppend() {
				return "", false
			}
			hasText = true
		case "m":
			hasBlank = true
		case "n":
			minimum, maximum = min(minimum, item.number), max(maximum, item.number)
			allIntegers = allIntegers && math.Trunc(item.number) == item.number
		}
	}
	hasNumbers := !math.IsInf(minimum, 1)
	if hasBlank {
		expected["containsBlank"] = "1"
	}
	if hasNumbers {
		expected["containsNumber"] = "1"
		if hasText {
			expected["containsMixedTypes"] = "1"
		} else {
			expected["containsString"] = "0"
			if !hasBlank {
				expected["containsSemiMixedTypes"] = "0"
			}
		}
		if allIntegers {
			expected["containsInteger"] = "1"
		}
	}
	attrs := make(map[string]string, len(attributes))
	for _, attr := range attributes {
		name := attr.Name.Local
		if _, duplicate := attrs[name]; duplicate || attr.Name.Space != "" {
			return "", false
		}
		attrs[name] = attr.Value
	}
	if hasNumbers && !allIntegers && attrs["containsInteger"] == "0" {
		expected["containsInteger"] = "0"
	}
	bounds := []struct {
		name  string
		value float64
	}{{"minValue", minimum}, {"maxValue", maximum}}
	if hasNumbers {
		for _, bound := range bounds {
			raw := attrs[bound.name]
			parsed, err := strconv.ParseFloat(raw, 64)
			if err != nil || parsed != bound.value {
				return "", false
			}
			expected[bound.name] = raw
		}
	}
	if len(attrs) != len(expected) {
		return "", false
	}
	for name, value := range expected {
		if attrs[name] != value || strings.Count(header, " "+name+`="`+value+`"`) != 1 {
			return "", false
		}
	}
	result := strings.Replace(header, ` count="`+originalCount+`"`, ` count="`+strconv.Itoa(len(original)+len(added))+`"`, 1)
	if !hasNumbers {
		return result, true
	}
	newMin, newMax := minimum, maximum
	for _, item := range added {
		if item.kind != "n" {
			continue
		}
		number := item.number
		newMin, newMax = min(newMin, number), max(newMax, number)
		if allIntegers && math.Trunc(number) != number {
			result = strings.Replace(result, ` containsInteger="1"`, "", 1)
			allIntegers = false
		}
	}
	for _, bound := range []struct {
		name      string
		old, next float64
	}{{"minValue", minimum, newMin}, {"maxValue", maximum, newMax}} {
		if bound.old != bound.next {
			result = strings.Replace(result, " "+bound.name+`="`+attrs[bound.name]+`"`,
				" "+bound.name+`="`+strconv.FormatFloat(bound.next, 'g', -1, 64)+`"`, 1)
		}
	}
	return result, true
}
