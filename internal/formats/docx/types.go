// Package docx edits bounded, plain text runs without reserializing unrelated OOXML.
package docx

import "errors"

var (
	ErrRevisionConflict  = errors.New("DOCX revision conflict; inspect the document again")
	ErrExternalChange    = errors.New("DOCX changed outside this session; reopen it before editing")
	ErrDocumentProtected = errors.New("DOCX editing restriction does not allow this operation")
	ErrWriterBusy        = errors.New("DOCX writer lock exists; another writer or interrupted save requires attention")
)

const (
	wordNS           = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	maxFileBytes     = 32 << 20
	maxPartBytes     = 16 << 20
	maxExpandedBytes = 64 << 20
	maxTextBytes     = 64 << 10
	maxRuns          = 10000
	maxOperations    = 1000
)

type Run struct {
	ParagraphStyleOnly    bool         `json:"paragraphStyleOnly,omitempty"`
	BreakTrackable        bool         `json:"breakTrackable,omitempty"`
	SplitNoteParagraph    bool         `json:"splitNoteParagraph,omitempty"`
	MergeSectionParagraph bool         `json:"mergeSectionParagraph,omitempty"`
	SplitSectionParagraph bool         `json:"splitSectionParagraph,omitempty"`
	SplitLayoutParagraph  bool         `json:"splitLayoutParagraph,omitempty"`
	BoldTrackable         bool         `json:"boldTrackable,omitempty"`
	ProofingLang          string       `json:"proofingLanguage,omitempty"`
	EastAsiaLang          string       `json:"eastAsiaProofingLanguage,omitempty"`
	Trackable             bool         `json:"trackable,omitempty"`
	Object                *ObjectInfo  `json:"object,omitempty"`
	Link                  *LinkInfo    `json:"link,omitempty"`
	Picture               *PictureInfo `json:"picture,omitempty"`
	CharacterStyleID      string       `json:"characterStyleId,omitempty"`
	BaseStyle             *InlineStyle `json:"baseStyle,omitempty"`
	Underline             bool         `json:"underline,omitempty"`
	Strike                bool         `json:"strike,omitempty"`
	Highlight             string       `json:"highlight,omitempty"`
	Vertical              string       `json:"vertical,omitempty"`
	ID                    string       `json:"id"`
	Text                  string       `json:"text"`
	Editable              bool         `json:"editable"`
	Bold                  bool         `json:"bold"`
	Italic                bool         `json:"italic"`
	SizeHalfPoints        int          `json:"sizeHalfPoints,omitempty"`
	Color                 string       `json:"color,omitempty"`
	Font                  string       `json:"font,omitempty"`
	EastAsiaFont          string       `json:"eastAsiaFont,omitempty"`
}

// Layout fields are bounded preview hints. They never participate in writes.
type PageLayout struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
	Left   int `json:"left"`
}

type ListDefinition struct {
	parentNumber int

	Compound bool   `json:"compound,omitempty" jsonschema:"For a fresh numbered list, include the parent counter at each deeper level. Omit for bullets and restarts"`
	Key      string `json:"key" jsonschema:"Batch-local reference key for new list paragraphs"`
	Kind     string `json:"kind,omitempty" jsonschema:"For a fresh definition: bullet, decimal, upperRoman, lowerRoman, upperLetter, or lowerLetter"`
	SourceID int    `json:"sourceId,omitempty" jsonschema:"Existing list instance ID to restart. Omit kind"`
	Level    int    `json:"level,omitempty" jsonschema:"Zero-based level of the existing list to restart, default 0. A sublevel must only reference its own counter"`
	Start    int    `json:"start,omitempty" jsonschema:"Start number for the format. Required to restart an existing instance"`
}

type ParagraphList struct {
	ID    int    `json:"id,omitempty" jsonschema:"Existing list ID or zero to remove numbering"`
	Key   string `json:"key,omitempty" jsonschema:"Reference a define_list key from the same batch instead of ID"`
	Level int    `json:"level,omitempty" jsonschema:"Zero-based level from 0 to 8"`
}

type ParagraphFormat struct {
	Tabs          []TabStop      `json:"tabs,omitempty"`
	List          *ParagraphList `json:"list,omitempty"`
	StyleID       *string        `json:"styleId,omitempty"`
	Align         string         `json:"align,omitempty"`
	Left          *int           `json:"left,omitempty"`
	Right         *int           `json:"right,omitempty"`
	FirstLine     *int           `json:"firstLine,omitempty"`
	Hanging       *int           `json:"hanging,omitempty"`
	Before        *int           `json:"before,omitempty"`
	After         *int           `json:"after,omitempty"`
	Line          *int           `json:"line,omitempty"`
	LineRule      string         `json:"lineRule,omitempty"`
	Bidi          *bool          `json:"bidi,omitempty"`
	TextDirection string         `json:"textDirection,omitempty"`
}
type ParagraphLayout struct {
	Tabs          []TabStop `json:"tabs,omitempty"`
	Left          *int      `json:"left,omitempty"`
	Right         *int      `json:"right,omitempty"`
	FirstLine     *int      `json:"firstLine,omitempty"`
	Hanging       *int      `json:"hanging,omitempty"`
	Line          *int      `json:"line,omitempty"`
	LineRule      string    `json:"lineRule,omitempty"`
	Bidi          bool      `json:"bidi,omitempty"`
	TextDirection string    `json:"textDirection,omitempty"`
	Align         string    `json:"align,omitempty"`
	Before        *int      `json:"before,omitempty"`
	After         *int      `json:"after,omitempty"`

	logicalStartIndent bool
	logicalEndIndent   bool
}

type ListInfo struct {
	ID       int             `json:"id"`
	Levels   []ListLevelInfo `json:"levels"`
	Template *ListTemplate   `json:"template,omitempty"`
}

type ListTemplate struct {
	Kind     string `json:"kind"`
	Start    int    `json:"start"`
	Compound bool   `json:"compound,omitempty"`
}
type ListLevelInfo struct {
	Level   int              `json:"level"`
	Kind    string           `json:"kind"`
	Text    string           `json:"text"`
	Start   int              `json:"start"`
	Legal   bool             `json:"legal,omitempty"`
	Restart *int             `json:"restart,omitempty"`
	Layout  *ListLevelLayout `json:"layout,omitempty"`
}

type ListLevelLayout struct {
	Left    int    `json:"left"`
	Hanging int    `json:"hanging"`
	Align   string `json:"align"`
	Suffix  string `json:"suffix"`
	Tab     *int   `json:"tab,omitempty"`
}

type ListIndent struct {
	Left        *int `json:"left,omitempty"`
	Hanging     *int `json:"hanging,omitempty"`
	FirstLine   *int `json:"firstLine,omitempty"`
	Unsupported bool `json:"unsupported,omitempty"`
}
type Paragraph struct {
	SmartArtInsertable bool                 `json:"smartArtInsertable,omitempty"`
	CheckboxInsertable bool                 `json:"checkboxInsertable,omitempty"`
	RepeatInsertable   bool                 `json:"repeatSectionInsertable,omitempty"`
	CompoundRestart    *CompoundRestartInfo `json:"compoundRestart,omitempty"`
	BreakRevision      *ObjectInfo          `json:"breakRevision,omitempty"`
	MergeTrackable     bool                 `json:"mergeTrackable,omitempty"`
	MoveNoteUp         bool                 `json:"moveNoteUp,omitempty"`
	MoveNoteDown       bool                 `json:"moveNoteDown,omitempty"`
	MoveCommentUp      bool                 `json:"moveCommentUp,omitempty"`
	MoveCommentDown    bool                 `json:"moveCommentDown,omitempty"`
	AlignmentTrackable bool                 `json:"alignmentTrackable,omitempty"`
	AlignmentRevision  *ObjectInfo          `json:"alignmentRevision,omitempty"`
	MoveHyperlinkUp    bool                 `json:"moveHyperlinkUp,omitempty"`
	MoveHyperlinkDown  bool                 `json:"moveHyperlinkDown,omitempty"`
	MoveBookmarkUp     bool                 `json:"moveBookmarkUp,omitempty"`
	MoveBookmarkDown   bool                 `json:"moveBookmarkDown,omitempty"`
	List               *ParagraphList       `json:"list,omitempty"`
	ListLabel          string               `json:"listLabel,omitempty"`
	Anchor             string               `json:"anchor,omitempty"`
	OutlineLevel       *int                 `json:"outlineLevel,omitempty"`
	OutlineOverride    *int                 `json:"outlineOverride,omitempty"`
	SectionID          string               `json:"sectionId,omitempty"`
	StyleID            string               `json:"styleId,omitempty"`
	StructureEditable  bool                 `json:"structureEditable"`
	PageBreakBefore    bool                 `json:"pageBreakBefore,omitempty"`
	PageBreakAfter     bool                 `json:"pageBreakAfter,omitempty"`
	ColumnBreakAfter   bool                 `json:"columnBreakAfter,omitempty"`
	ID                 string               `json:"id"`
	Runs               []Run                `json:"runs"`
	Layout             *ParagraphLayout     `json:"layout,omitempty"`

	InheritedListIndent *ListIndent `json:"inheritedListIndent,omitempty"`
	DirectListIndent    *ListIndent `json:"directListIndent,omitempty"`
}

type Cell struct {
	ID         string      `json:"id"`
	Paragraphs []Paragraph `json:"paragraphs"`
}

type Row struct {
	Height int    `json:"height,omitempty"`
	Cells  []Cell `json:"cells"`
}

type Block struct {
	TableFigureOrderProtected      bool   `json:"tableFigureOrderProtected,omitempty"`
	TableCaptionReferenceProtected bool   `json:"tableCaptionReferenceProtected,omitempty"`
	TableCaptionReference          string `json:"tableCaptionReference,omitempty"`

	TableCaptionInsertable bool       `json:"tableCaptionInsertable,omitempty"`
	PrependParagraph       bool       `json:"prependParagraph,omitempty"`
	TableEditable          bool       `json:"tableEditable,omitempty"`
	ID                     string     `json:"id"`
	Type                   string     `json:"type"`
	Paragraph              *Paragraph `json:"paragraph,omitempty"`
	Rows                   []Row      `json:"rows,omitempty"`
}

type HistoryState struct {
	Undo      int    `json:"undo"`
	Redo      int    `json:"redo"`
	UndoActor string `json:"undoActor,omitempty"`
	RedoActor string `json:"redoActor,omitempty"`
}
type HistoryInput struct {
	SessionID    string `json:"sessionId"`
	BaseRevision uint64 `json:"baseRevision"`
	Direction    string `json:"direction" jsonschema:"undo or redo"`
}

// Protection is the effective document-wide edit mode. Individual format
// capabilities remain subject to this mode.
type Protection string

const (
	ProtectionReadOnly       Protection = "readOnly"
	ProtectionComments       Protection = "comments"
	ProtectionTrackedChanges Protection = "trackedChanges"
	ProtectionForms          Protection = "forms"
)

type Snapshot struct {
	Protection        Protection      `json:"protection,omitempty"`
	Lists             []ListInfo      `json:"lists,omitempty"`
	Comments          []ReviewComment `json:"comments,omitempty"`
	TrackedChanges    bool            `json:"trackedChanges,omitempty"`
	Bookmarks         []BookmarkInfo  `json:"bookmarks,omitempty"`
	EvenAndOddHeaders *bool           `json:"evenAndOddHeaders,omitempty"`
	DefaultTabStop    *int            `json:"defaultTabStop,omitempty"`
	Sections          []SectionInfo   `json:"sections"`
	Styles            []StyleInfo     `json:"styles"`
	History           HistoryState    `json:"history"`
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Revision          uint64          `json:"revision"`
	Sequence          uint64          `json:"sequence"`
	Blocks            []Block         `json:"blocks"`
	Page              *PageLayout     `json:"page,omitempty"`
	Warnings          []string        `json:"warnings"`
}

// ParagraphContent references formatting in the inspected revision. Repeated
// source paragraphs create new identities rather than cloning OOXML IDs.
// NewIdentity reserves a copy even when it precedes the original paragraph.
type ParagraphContent struct {
	Format        *ParagraphFormat `json:"format,omitempty"`
	SourceID      string           `json:"sourceId"`
	Runs          []RunContent     `json:"runs"`
	NewIdentity   bool             `json:"newIdentity,omitempty" jsonschema:"Allocate a fresh paragraph identity even before the original source"`
	StyleDefaults bool             `json:"styleDefaults,omitempty" jsonschema:"Use the chosen style as the base of a new body paragraph rather than copying the source's direct paragraph properties"`
}

// InlineStyle contains explicit, bounded clipboard formatting overrides. Source
// run properties not named here remain unchanged.
type InlineStyle struct {
	ProofingLang   string  `json:"proofingLanguage,omitempty" jsonschema:"BCP 47 tag for Latin-script spelling and grammar"`
	EastAsiaLang   string  `json:"eastAsiaProofingLanguage,omitempty" jsonschema:"BCP 47 tag for East Asian spelling and grammar"`
	StyleID        *string `json:"styleId,omitempty"`
	Reset          bool    `json:"reset,omitempty"`
	Underline      *bool   `json:"underline,omitempty"`
	Strike         *bool   `json:"strike,omitempty"`
	Highlight      string  `json:"highlight,omitempty"`
	Vertical       string  `json:"vertical,omitempty"`
	Bold           *bool   `json:"bold,omitempty"`
	Italic         *bool   `json:"italic,omitempty"`
	Color          string  `json:"color,omitempty"`
	Font           string  `json:"font,omitempty"`
	LatinFont      string  `json:"latinFont,omitempty" jsonschema:"Override only the ASCII and High ANSI typefaces; takes precedence over font for those slots"`
	EastAsiaFont   string  `json:"eastAsiaFont,omitempty" jsonschema:"Override only the East Asian typeface; takes precedence over font for that slot"`
	SizeHalfPoints *int    `json:"sizeHalfPoints,omitempty"`
}
type RunContent struct {
	UseParagraphDefaults bool         `json:"useParagraphDefaults,omitempty" jsonschema:"Use the destination paragraph style for this run without copying run properties from the source"`
	Style                *InlineStyle `json:"style,omitempty"`
	SourceID             string       `json:"sourceId"`
	Text                 string       `json:"text"`
}

type StyleDefinition struct {
	ID             string           `json:"id"`
	Name           string           `json:"name,omitempty"`
	Kind           string           `json:"kind"`
	BasedOn        *string          `json:"basedOn,omitempty"`
	NextStyleID    *string          `json:"nextStyleId,omitempty" jsonschema:"Following paragraph style ID. Omit to preserve; set to an empty string to remove the explicit link."`
	Run            *InlineStyle     `json:"run,omitempty"`
	Paragraph      *ParagraphFormat `json:"paragraph,omitempty"`
	ClearParagraph []string         `json:"clearParagraph,omitempty" jsonschema:"Paragraph properties to inherit again: align, bidi, textDirection, left, right, firstLine, before, after, or line."`
}
type StyleInfo struct {
	OutlineLevel       *int                     `json:"outlineLevel,omitempty"`
	ID                 string                   `json:"id"`
	Name               string                   `json:"name"`
	Kind               string                   `json:"kind"`
	BasedOn            string                   `json:"basedOn,omitempty"`
	NextStyleID        string                   `json:"nextStyleId,omitempty"`
	NextStyleProtected bool                     `json:"nextStyleProtected,omitempty"`
	Editable           bool                     `json:"editable"`
	Run                *InlineStyle             `json:"run,omitempty"`
	Paragraph          *ParagraphFormat         `json:"paragraph,omitempty"`
	Following          *FollowingParagraphStyle `json:"following,omitempty"`
}

type FollowingParagraphStyle struct {
	ID           string           `json:"id"`
	Layout       *ParagraphLayout `json:"layout,omitempty"`
	OutlineLevel *int             `json:"outlineLevel,omitempty"`
	Run          Run              `json:"run"`
}
type TrackedRunFormat struct {
	Italic    *bool `json:"italic,omitempty"`
	Underline *bool `json:"underline,omitempty"`
	Strike    *bool `json:"strike,omitempty"`
}

type Operation struct {
	SmartArtWidthEMU  *int                   `json:"smartArtWidthEmu,omitempty" jsonschema:"Proportional native inline SmartArt width in EMUs for resize_smartart"`
	SmartArtStructure *SmartArtStructureEdit `json:"smartArtStructure,omitempty" jsonschema:"Append or delete the terminal step of a supported Basic Process"`
	Checkbox          *CheckboxEdit          `json:"checkbox,omitempty" jsonschema:"Initial or current and new states for a Word checkbox content control"`
	RepeatInsert      *RepeatSectionInsert   `json:"repeatSectionInsert,omitempty" jsonschema:"Title and 1 to 32 nonempty plain text items for insert_repeat_section"`
	SmartArtItem      *int                   `json:"smartArtItem,omitempty" jsonschema:"One-based editable Basic Process item for update_smartart_text"`
	RepeatSection     *RepeatSectionEdit     `json:"repeatSection,omitempty" jsonschema:"Item action for edit_repeat_section"`
	ControlDateFormat string                 `json:"controlDateFormat,omitempty" jsonschema:"Display format for insert_control_date: yyyy-MM-dd (default), yyyy.MM.dd, or MM/dd/yyyy"`
	EmbeddedBase64    string                 `json:"embeddedBase64,omitempty" jsonschema:"Base64 of a local Office file up to 512 KiB for update_embedded_package"`
	ListStart         *int                   `json:"listStart,omitempty" jsonschema:"Starting direct-child number for restart_compound_sublevel, from 1 to 9999"`
	SmartArtInsert    *SmartArtInsert        `json:"smartArtInsert,omitempty" jsonschema:"Native Basic Process labels for insert_smartart"`
	ChartInsert       *ChartInsert           `json:"chartInsert,omitempty" jsonschema:"Title and literal points for insert_chart"`
	ChartValue        *ChartValueEdit        `json:"chartValue,omitempty"`
	Alignment         string                 `json:"alignment,omitempty" jsonschema:"Set paragraph alignment with track_paragraph_alignment: start, center, end, or justify"`
	TrackedRunFormat  *TrackedRunFormat      `json:"trackedRunFormat,omitempty" jsonschema:"Direct italic, underline, or strikethrough toggles for track_run_format"`
	Bold              *bool                  `json:"bold,omitempty" jsonschema:"Set bold for track_run_bold"`
	ListDefinition    *ListDefinition        `json:"listDefinition,omitempty"`
	Table             *TableEdit             `json:"table,omitempty"`
	Math              *MathEdit              `json:"math,omitempty"`
	Comment           *CommentEdit           `json:"comment,omitempty"`
	Reference         *ReferenceEdit         `json:"reference,omitempty"`
	Image             *ImageEdit             `json:"image,omitempty"`
	Boundary          string                 `json:"boundary,omitempty" jsonschema:"page_before, no_page_before, no_page_after, column_after, no_column_after, section_next_page, section_next_column, section_continuous, section_even_page, section_odd_page, remove_section, move_section_earlier, or move_section_later"`
	DefaultTabStop    *int                   `json:"defaultTabStop,omitempty" jsonschema:"Document-wide automatic tab interval in twips (1 through 32767) for update_default_tab_stop"`
	EvenAndOddHeaders *bool                  `json:"evenAndOddHeaders,omitempty" jsonschema:"Document-wide odd/even header and footer setting for update_header_parity"`
	SectionID         string                 `json:"sectionId,omitempty"`
	Section           *SectionFormat         `json:"section,omitempty"`
	StyleDefinition   *StyleDefinition       `json:"styleDefinition,omitempty"`
	EndTargetID       string                 `json:"endTargetId,omitempty" jsonschema:"Last contiguous paragraph ID for replace_paragraphs"`
	Paragraphs        []ParagraphContent     `json:"paragraphs,omitempty" jsonschema:"Ordered replacement paragraphs with source paragraph and run formatting IDs"`
	Type              string                 `json:"type" jsonschema:"replace_run_text, replace_cell_text, replace_paragraphs, define_style, update_section, update_header_parity, update_default_tab_stop, update_boundary, update_image, update_embedded_package, update_reference, add_comment, resolve_comment, reopen_comment, update_math, define_list, restart_compound_sublevel, update_table, move_bookmark_up, move_bookmark_down, move_note_up, move_note_down, move_comment_up, move_comment_down, split_note_paragraph, split_section_paragraph, merge_section_paragraph, split_layout_paragraph, accept_revision, reject_revision, track_run_text, track_run_bold, track_run_format, track_paragraph_break, track_paragraph_merge, track_paragraph_alignment, insert_control_text, insert_control_date, insert_control_choice, insert_control_checkbox, update_control_checkbox, update_control_text, update_control_date, update_control_choice, edit_repeat_section, insert_repeat_section, insert_smartart, move_smartart_up, move_smartart_down, resize_smartart, delete_smartart, update_smartart_text, update_smartart_structure, unwrap_control, update_textbox_text, insert_textbox, resize_textbox, delete_textbox, reply_comment, insert_picture_caption, move_hyperlink_up, move_hyperlink_down, insert_chart, update_chart_title, resize_chart, update_chart_value, delete_chart, move_chart_up, move_chart_down, move_shape_up, move_shape_down, update_shape_anchor, insert_rectangle, insert_line, resize_line, delete_line, update_rectangle_colors, delete_rectangle, resize_rectangle, or edit_picture_caption, move_picture_caption_up, move_picture_caption_down, move_picture_caption_previous_cell, move_picture_caption_next_cell"`
	TargetID          string                 `json:"targetId,omitempty" jsonschema:"Editable run or paragraph ID from the current get_docx snapshot"`
	ExpectedText      string                 `json:"expectedText,omitempty" jsonschema:"Exact current text, including whitespace"`
	Text              string                 `json:"text,omitempty" jsonschema:"Replacement text without tabs. LF is an inline Word line break. For split_note_paragraph, split_section_paragraph, split_layout_paragraph and track_paragraph_break, send the exact text before the split"`
	ChartWidthEMU     *int                   `json:"chartWidthEmu,omitempty" jsonschema:"New inline chart width in EMUs for resize_chart"`
	TextBoxSize       *TextBoxSizeEdit       `json:"textBoxSize,omitempty"`
	ShapeAnchor       *ShapeAnchorOffset     `json:"shapeAnchor,omitempty"`
	LineSize          *LineSizeEdit          `json:"lineSize,omitempty"`
	ChoiceOptions     []ControlChoiceOption  `json:"choiceOptions,omitempty" jsonschema:"Two through 32 unique dropdown options for insert_control_choice"`
	RectangleSize     *RectangleSizeEdit     `json:"rectangleSize,omitempty"`
	RectangleColors   *RectangleColorEdit    `json:"rectangleColors,omitempty"`
}

type ApplyInput struct {
	SessionID    string      `json:"sessionId" jsonschema:"Document session ID from get_docx"`
	BaseRevision uint64      `json:"baseRevision" jsonschema:"Revision from get_docx"`
	Operations   []Operation `json:"operations"`
}

// InitialBlock is deliberately separate from an imported document's model.
// Creating simple content must never normalize arbitrary imported XML.
type InitialBlock struct {
	Type string     `json:"type" jsonschema:"paragraph or table"`
	Text string     `json:"text,omitempty"`
	Rows [][]string `json:"rows,omitempty"`
}

type Event struct {
	HistoryDirection string `json:"historyDirection,omitempty"`
	TextOnly         bool   `json:"textOnly,omitempty"`
	Sequence         uint64 `json:"sequence"`
	Revision         uint64 `json:"revision"`
	Actor            string `json:"actor"`
	Type             string `json:"type"`
}
