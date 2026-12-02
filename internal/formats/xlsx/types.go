package xlsx

import (
	"sync"

	"github.com/xuri/excelize/v2"
)

type Cell struct {
	Address            string     `json:"address"`
	Value              string     `json:"value"`
	Formula            string     `json:"formula,omitempty"`
	FormulaValueStatus string     `json:"formulaValueStatus,omitempty"`
	Style              *CellStyle `json:"style,omitempty"`
}

type CellStyle struct {
	Bold         bool    `json:"bold,omitempty"`
	Italic       bool    `json:"italic,omitempty"`
	FontFamily   string  `json:"fontFamily,omitempty"`
	FontSize     float64 `json:"fontSize,omitempty"`
	FontColor    string  `json:"fontColor,omitempty"`
	FillColor    string  `json:"fillColor,omitempty"`
	NumberFormat string  `json:"numberFormat,omitempty"`
}

type Range struct {
	Sheet                 string                    `json:"sheet"`
	Ref                   string                    `json:"ref"`
	Rows                  [][]Cell                  `json:"rows"`
	Merges                []string                  `json:"merges,omitempty"`
	Validations           []DataValidation          `json:"validations,omitempty"`
	ConditionalFormatting []ConditionalFormat       `json:"conditionalFormatting,omitempty"`
	ConditionalRules      []EditableConditionalRule `json:"conditionalRules,omitempty"`
	Tables                []TableInfo               `json:"tables,omitempty"`
	HiddenRows            []int                     `json:"hiddenRows,omitempty"`
}

type ValidationRangeList struct {
	Sheet   string   `json:"sheet"`
	Range   string   `json:"range"`
	Options []string `json:"options"`
}

type NamedValidationList struct {
	Name string `json:"name"`
	ValidationRangeList
}

type DataValidation struct {
	RangeList        *ValidationRangeList `json:"rangeList,omitempty"`
	NamedList        *NamedValidationList `json:"namedList,omitempty"`
	Range            string               `json:"range"`
	Type             string               `json:"type"`
	Operator         string               `json:"operator,omitempty"`
	Formula1         string               `json:"formula1,omitempty"`
	Formula2         string               `json:"formula2,omitempty"`
	AllowBlank       bool                 `json:"allowBlank,omitempty"`
	ShowDropDown     bool                 `json:"showDropDown,omitempty"`
	ShowErrorMessage bool                 `json:"showErrorMessage,omitempty"`
	Error            string               `json:"error,omitempty"`
	ErrorTitle       string               `json:"errorTitle,omitempty"`
	ShowInputMessage bool                 `json:"showInputMessage,omitempty"`
	Prompt           string               `json:"prompt,omitempty"`
	PromptTitle      string               `json:"promptTitle,omitempty"`
	Date1904         bool                 `json:"date1904,omitempty"`
}

type ConditionalFormat struct {
	Range        string     `json:"range"`
	Priority     int        `json:"priority,omitempty"`
	StopIfTrue   bool       `json:"stopIfTrue,omitempty"`
	Type         string     `json:"type"`
	Criteria     string     `json:"criteria,omitempty"`
	Value        string     `json:"value,omitempty"`
	MinType      string     `json:"minType,omitempty"`
	MidType      string     `json:"midType,omitempty"`
	MaxType      string     `json:"maxType,omitempty"`
	MinValue     string     `json:"minValue,omitempty"`
	MidValue     string     `json:"midValue,omitempty"`
	MaxValue     string     `json:"maxValue,omitempty"`
	MinColor     string     `json:"minColor,omitempty"`
	MidColor     string     `json:"midColor,omitempty"`
	MaxColor     string     `json:"maxColor,omitempty"`
	BarColor     string     `json:"barColor,omitempty"`
	BarOnly      bool       `json:"barOnly,omitempty"`
	BarSolid     bool       `json:"barSolid,omitempty"`
	AboveAverage bool       `json:"aboveAverage,omitempty"`
	Percent      bool       `json:"percent,omitempty"`
	Style        *CellStyle `json:"style,omitempty"`
}

type SheetObjects struct {
	Sheet     string       `json:"sheet"`
	Images    []SheetImage `json:"images,omitempty"`
	Charts    []SheetChart `json:"charts,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
}

type SheetImage struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	AltText  string `json:"altText,omitempty"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
	Row      int    `json:"row"`
	Column   int    `json:"column"`
	OffsetX  int    `json:"offsetX,omitempty"`
	OffsetY  int    `json:"offsetY,omitempty"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}

type SheetChart struct {
	ID      string        `json:"id"`
	Title   string        `json:"title,omitempty"`
	Type    string        `json:"type"`
	Row     int           `json:"row"`
	Column  int           `json:"column"`
	OffsetX int           `json:"offsetX,omitempty"`
	OffsetY int           `json:"offsetY,omitempty"`
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	Series  []ChartSeries `json:"series"`
}

type ChartSeries struct {
	Name          string    `json:"name,omitempty"`
	Categories    []string  `json:"categories"`
	Values        []float64 `json:"values"`
	SourceIndex   int       `json:"sourceIndex,omitempty"`
	CategoryRange string    `json:"categoryRange,omitempty"`
	ValueRange    string    `json:"valueRange,omitempty"`
}

type Operation struct {
	Type             string           `json:"type" jsonschema:"Operation type: set_cell, set_formula, paste_range, set_format, merge_cells, unmerge_cells, insert_rows, delete_rows, insert_columns, delete_columns, add_sheet, rename_sheet, delete_sheet, add_image, set_image, delete_image, add_chart, set_chart_series, set_chart, delete_chart, set_data_validation, delete_data_validation, set_conditional_format, delete_conditional_format, create_table, set_table_filter, clear_table_filter, resize_table, sort_table, create_pivot, refresh_pivot, or configure_pivot"`
	Sheet            string           `json:"sheet" jsonschema:"Worksheet name, or new worksheet name for add_sheet"`
	NewName          string           `json:"newName,omitempty" jsonschema:"Replacement worksheet name for rename_sheet"`
	Cell             string           `json:"cell,omitempty" jsonschema:"A1-style cell address for a single-cell operation"`
	Range            string           `json:"range,omitempty" jsonschema:"A1-style range for a paste, format, merge, or validation operation"`
	Value            any              `json:"value,omitempty" jsonschema:"Cell value for set_cell"`
	Formula          string           `json:"formula,omitempty" jsonschema:"Formula for set_formula, with or without a leading equals sign"`
	Cells            [][]CellInput    `json:"cells,omitempty" jsonschema:"Rectangular cell matrix for paste_range"`
	Format           *CellFormat      `json:"format,omitempty" jsonschema:"Partial formatting for set_format"`
	Index            int              `json:"index,omitempty" jsonschema:"One-based row or column index for a structural operation"`
	Count            int              `json:"count,omitempty" jsonschema:"Number of rows or columns for a structural operation"`
	ObjectID         string           `json:"objectId,omitempty" jsonschema:"Sheet object identifier returned by get_sheet_objects"`
	TargetCell       string           `json:"targetCell,omitempty" jsonschema:"A1-style destination anchor for an image or chart"`
	OffsetX          int              `json:"offsetX,omitempty" jsonschema:"Horizontal object offset in pixels"`
	OffsetY          int              `json:"offsetY,omitempty" jsonschema:"Vertical object offset in pixels"`
	Width            int              `json:"width,omitempty" jsonschema:"Object width in pixels"`
	Height           int              `json:"height,omitempty" jsonschema:"Object height in pixels"`
	Title            *string          `json:"title,omitempty" jsonschema:"Replacement chart title, including an empty title"`
	Validation       *ValidationRule  `json:"validation,omitempty" jsonschema:"Native rule for set_data_validation"`
	Conditional      *ConditionalRule `json:"conditional,omitempty" jsonschema:"Native rule for set_conditional_format"`
	RulePriority     *int             `json:"rulePriority,omitempty" jsonschema:"Existing conditional rule priority for update or deletion"`
	Chart            *ChartInput      `json:"chart,omitempty" jsonschema:"Worksheet chart type and saved data references"`
	ChartSeriesIndex *int             `json:"chartSeriesIndex,omitempty" jsonschema:"One-based existing series position for set_chart_series"`
	ImageBase64      string           `json:"imageBase64,omitempty" jsonschema:"For add_image, PNG or JPEG base64 without a data URI prefix, up to 512 KiB decoded"`
	Pivot            *PivotSpec       `json:"pivot,omitempty" jsonschema:"Local pivot fields for create_pivot or configure_pivot"`
	TableSort        *TableSort       `json:"tableSort,omitempty" jsonschema:"Sort column and order for sort_table"`
	TableName        string           `json:"tableName,omitempty" jsonschema:"Unique native table name for table operations or as the source for create_pivot"`
	TableAutoFilter  *bool            `json:"tableAutoFilter,omitempty" jsonschema:"Include native filter buttons when creating a table; defaults to true"`
	TableFilter      *TableFilter     `json:"tableFilter,omitempty" jsonschema:"Literal text selection for set_table_filter"`
}

type CellFormat struct {
	Bold         *bool    `json:"bold,omitempty"`
	Italic       *bool    `json:"italic,omitempty"`
	FontFamily   *string  `json:"fontFamily,omitempty"`
	FontSize     *float64 `json:"fontSize,omitempty"`
	FontColor    *string  `json:"fontColor,omitempty"`
	FillColor    *string  `json:"fillColor,omitempty"`
	NumberFormat *string  `json:"numberFormat,omitempty"`
}

type CellInput struct {
	Value   any    `json:"value,omitempty" jsonschema:"Cell value"`
	Formula string `json:"formula,omitempty" jsonschema:"Formula with or without a leading equals sign"`
}

type CellChange struct {
	Cell    string `json:"cell"`
	Value   any    `json:"value,omitempty"`
	Formula string `json:"formula,omitempty"`
}

type Event struct {
	Sequence uint64       `json:"sequence"`
	Revision uint64       `json:"revision"`
	Actor    string       `json:"actor"`
	Type     string       `json:"type"`
	Sheet    string       `json:"sheet,omitempty"`
	Cell     string       `json:"cell,omitempty"`
	Range    string       `json:"range,omitempty"`
	Text     string       `json:"text,omitempty"`
	State    string       `json:"state,omitempty"`
	Cells    []CellChange `json:"cells,omitempty"`
	Format   *CellFormat  `json:"format,omitempty"`
	Index    int          `json:"index,omitempty"`
	Count    int          `json:"count,omitempty"`
	CanUndo  *bool        `json:"canUndo,omitempty"`
	CanRedo  *bool        `json:"canRedo,omitempty"`
}

type Presence struct {
	Sheet string `json:"sheet" jsonschema:"Worksheet name"`
	Range string `json:"range" jsonschema:"Selected A1-style cell or range"`
	State string `json:"state,omitempty" jsonschema:"Presence state: selecting, editing, or idle"`
}

type Snapshot struct {
	Sequence        uint64            `json:"sequence"`
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Sheets          []string          `json:"sheets"`
	SheetDimensions []SheetDimensions `json:"sheetDimensions"`
	Date1904        bool              `json:"date1904,omitempty"`
	Warnings        []FeatureWarning  `json:"warnings,omitempty"`
	CanUndo         bool              `json:"canUndo"`
	CanRedo         bool              `json:"canRedo"`
	Revision        uint64            `json:"revision"`
	FormulaPolicy   FormulaPolicy     `json:"formulaPolicy"`
}

type Inspection struct {
	Name          string           `json:"name"`
	Sheets        []string         `json:"sheets"`
	Warnings      []FeatureWarning `json:"warnings,omitempty"`
	FormulaPolicy FormulaPolicy    `json:"formulaPolicy"`
}

type FormulaPolicy struct {
	Storage             string `json:"storage"`
	ServerCalculation   string `json:"serverCalculation"`
	BrowserCalculation  string `json:"browserCalculation"`
	NativeRecalculation string `json:"nativeRecalculation"`
}

type FeatureWarning struct {
	Feature string `json:"feature"`
	Message string `json:"message"`
}

type SheetDimensions struct {
	Name    string `json:"name"`
	Rows    int    `json:"rows"`
	Columns int    `json:"columns"`
}

type Session struct {
	currentHash       string
	persistence       persistenceIO
	mu                sync.RWMutex
	id                string
	path              string
	file              *excelize.File
	revision          uint64
	sequence          uint64
	history           []Event
	subscribers       map[chan Event]struct{}
	dimensions        map[string]SheetDimensions
	warnings          []FeatureWarning
	undoHistory       [][]byte
	redoHistory       [][]byte
	historyStore      *historyStore
	hasFormulas       bool
	protections       map[string]protectedSheet
	validationDisplay validationDisplayState
	packageLimits     workbookPackageLimits
	historyLimits     historyLimits
}
