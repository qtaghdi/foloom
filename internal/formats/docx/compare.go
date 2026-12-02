package docx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

const maxCompareBlocks = 2000

type CompareRange struct {
	Start int `json:"start" jsonschema:"First body block, numbered from one"`
	End   int `json:"end" jsonschema:"Last body block, inclusive"`
}

type CompareSkip struct {
	Original *CompareRange `json:"original,omitempty"`
	Revised  *CompareRange `json:"revised,omitempty"`
	Reason   string        `json:"reason" jsonschema:"ambiguous or unsupported"`
}

type CompareReport struct {
	Changed int           `json:"changed" jsonschema:"Body paragraphs represented with tracked changes"`
	Skipped []CompareSkip `json:"skipped" jsonschema:"Body block ranges where comparison did not apply an edit"`
}

type compareBlock struct {
	identity  string
	signature [32]byte
	empty     bool
	text      string
	edit      target
}

// Compare builds a new review package from two committed versions. It exclusively
// patches the original document part, keeping the original style and relationships.
func Compare(ctx context.Context, original, revised []byte) ([]byte, CompareReport, error) {
	var report CompareReport
	if err := ctx.Err(); err != nil {
		return nil, report, err
	}
	before, err := loadPackage(original)
	if err != nil {
		return nil, report, fmt.Errorf("original DOCX: %w", err)
	}
	after, err := loadPackage(revised)
	if err != nil {
		return nil, report, fmt.Errorf("revised DOCX: %w", err)
	}
	if !before.protection.allows("track_run_text") {
		return nil, report, ErrDocumentProtected
	}
	left, leftRoot, err := compareBody(before)
	if err != nil {
		return nil, report, err
	}
	right, _, err := compareBody(after)
	if err != nil {
		return nil, report, err
	}
	report.Skipped = []CompareSkip{}
	var edits []replacement
	var used map[int64]bool
	var nextID int64
	date := time.Now().UTC().Format(time.RFC3339)
	anchor, valid := compareAnchors(left, right)
	if !valid {
		report.Skipped = append(report.Skipped, skipCompareRange(0, len(left), 0, len(right), "ambiguous"))
		return bytes.Clone(original), report, nil
	}
	leftCount, rightCount := compareSignatures(left), compareSignatures(right)
	process := func(li, le, ri, re int, identified bool) error {
		if li == le && ri == re {
			return nil
		}
		if le-li == re-ri {
			same := true
			for i := 0; i < le-li; i++ {
				if left[li+i].signature != right[ri+i].signature {
					same = false
					break
				}
			}
			if same {
				return nil
			}
		}
		if le-li != 1 || re-ri != 1 {
			report.Skipped = append(report.Skipped, skipCompareRange(li, le, ri, re, "ambiguous"))
			return nil
		}
		base, other := left[li], right[ri]
		if base.signature == other.signature {
			return nil
		}
		if !identified && (leftCount[base.signature] != 1 || rightCount[other.signature] != 1 ||
			(base.identity != "" && other.identity != "" && base.identity != other.identity)) {
			report.Skipped = append(report.Skipped, skipCompareRange(li, le, ri, re, "ambiguous"))
			return nil
		}
		if !base.edit.trackable || (!other.empty && !other.edit.trackable) || base.text == other.text {
			report.Skipped = append(report.Skipped, skipCompareRange(li, le, ri, re, "unsupported"))
			return nil
		}
		if used == nil {
			used = before.revisionIDs(leftRoot)
		}
		edit, err := trackedTextEdit(before.document, base.edit, Operation{ExpectedText: base.text, Text: other.text}, "Foloom", date, used, &nextID)
		if err != nil {
			return err
		}
		edits = append(edits, edit)
		report.Changed++
		return nil
	}
	li, ri := 0, 0
	for _, pair := range anchor {
		if err := ctx.Err(); err != nil {
			return nil, report, err
		}
		if err := process(li, pair[0], ri, pair[1], false); err != nil {
			return nil, report, err
		}
		if err := process(pair[0], pair[0]+1, pair[1], pair[1]+1, true); err != nil {
			return nil, report, err
		}
		li, ri = pair[0]+1, pair[1]+1
	}
	if err := process(li, len(left), ri, len(right), false); err != nil {
		return nil, report, err
	}
	if len(edits) == 0 {
		return bytes.Clone(original), report, nil
	}
	offset, size := 0, len(before.document)
	for _, edit := range edits {
		size += len(edit.data) - (edit.end - edit.start)
	}
	if size > maxPartBytes {
		return nil, report, fmt.Errorf("DOCX comparison exceeds document size limit")
	}
	document := make([]byte, 0, size)
	for _, edit := range edits {
		document = append(document, before.document[offset:edit.start]...)
		document = append(document, edit.data...)
		offset = edit.end
	}
	document = append(document, before.document[offset:]...)
	content, err := before.serializeParts(document, nil)
	if err != nil {
		return nil, report, err
	}
	candidate, err := loadPackage(content)
	if err != nil {
		return nil, report, err
	}
	if _, _, _, err = inspect(candidate.document, "comparison", 1); err != nil {
		return nil, report, err
	}
	return content, report, ctx.Err()
}

func compareBody(pkg *documentPackage) ([]compareBlock, *node, error) {
	root, err := parseXML(pkg.document)
	if err != nil {
		return nil, nil, err
	}
	body := root.child("body")
	if body == nil || len(body.children) > maxCompareBlocks+1 {
		return nil, nil, fmt.Errorf("DOCX comparison supports at most %d body blocks", maxCompareBlocks)
	}
	_, targets, _, err := inspectDocument(root, "comparison", 1, pkg.styles)
	if err != nil {
		return nil, nil, err
	}
	byRun := make(map[*node]target)
	for _, candidate := range targets {
		if candidate.trackable {
			byRun[candidate.run] = candidate
		}
	}
	ids := paragraphAnchors(root)
	blocks := make([]compareBlock, 0, len(body.children))
	for _, child := range body.children {
		if child.is("sectPr") {
			continue
		}
		block := compareBlock{signature: sha256.Sum256(pkg.document[child.start:child.end])}
		if child.is("p") {
			block.identity = ids[child]
			if run, plain := comparePlainRun(child); plain {
				block.edit = byRun[run]
				if run != nil {
					block.text = textContent(run)
				}
				block.empty = block.text == ""
				block.signature = sha256.Sum256([]byte("paragraph\x00" + block.text))
			}
		}
		blocks = append(blocks, block)
	}
	if len(blocks) > maxCompareBlocks {
		return nil, nil, fmt.Errorf("DOCX comparison supports at most %d body blocks", maxCompareBlocks)
	}
	return blocks, root, nil
}

func comparePlainRun(paragraph *node) (*node, bool) {
	if strings.TrimSpace(paragraph.text.String()) != "" || paragraph.has("sectPr") {
		return nil, false
	}
	var run *node
	for i, child := range paragraph.children {
		if child.is("pPr") && i == 0 && !child.has("ins") && !child.has("del") && !child.has("pPrChange") {
			continue
		}
		if !child.is("r") || run != nil || strings.TrimSpace(child.text.String()) != "" {
			return nil, false
		}
		run = child
		for j, part := range child.children {
			if part.is("rPr") && j == 0 && !part.has("rPrChange") {
				continue
			}
			if !part.is("t") || len(part.children) != 0 || !plainTextAttributes(part) || !validText(part.text.String()) {
				return nil, false
			}
		}
	}
	return run, run == nil || countChild(run, "t") <= 1
}

func compareSignatures(blocks []compareBlock) map[[32]byte]int {
	counts := make(map[[32]byte]int, len(blocks))
	for _, block := range blocks {
		counts[block.signature]++
	}
	return counts
}

// Stable IDs take precedence over equal text. Crossing anchors reveal moves or
// ambiguous identities. Neither is safe to turn into destructive-looking edits.
func compareAnchors(left, right []compareBlock) ([][2]int, bool) {
	rightIDs := make(map[string]int)
	rightText := make(map[[32]byte]int)
	for i, block := range right {
		if block.identity != "" {
			rightIDs[block.identity] = i
		}
		rightText[block.signature] = i
	}
	leftCount, rightCount := compareSignatures(left), compareSignatures(right)
	occupied := make(map[int]bool)
	pairs := make(map[int]int)
	for i, block := range left {
		if j, ok := rightIDs[block.identity]; ok && block.identity != "" {
			pairs[i], occupied[j] = j, true
		}
	}
	var anchors [][2]int
	last := -1
	for i, block := range left {
		j, fixed := pairs[i]
		if !fixed {
			if leftCount[block.signature] != 1 || rightCount[block.signature] != 1 {
				continue
			}
			j = rightText[block.signature]
			if occupied[j] {
				continue
			}
		}
		if j <= last {
			return nil, false
		}
		last = j
		anchors = append(anchors, [2]int{i, j})
	}
	return anchors, true
}

func skipCompareRange(li, le, ri, re int, reason string) CompareSkip {
	skip := CompareSkip{Reason: reason}
	if li < le {
		skip.Original = &CompareRange{Start: li + 1, End: le}
	}
	if ri < re {
		skip.Revised = &CompareRange{Start: ri + 1, End: re}
	}
	return skip
}
