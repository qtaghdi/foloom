export const externalDataReadOnlyFeature = 'external data (read-only)';

export interface WorkbookSnapshot {
  sequence: number;
  id: string;
  name: string;
  sheets: string[];
  sheetDimensions: SheetDimensions[];
  date1904?: boolean;
  warnings?: FeatureWarning[];
  canUndo: boolean;
  canRedo: boolean;
  revision: number;
  formulaPolicy: FormulaPolicy;
}

export interface FormulaPolicy {
  storage: 'preserved';
  serverCalculation: 'none';
  browserCalculation: 'preview';
  nativeRecalculation: 'requested_after_formula_affecting_edits';
}

export interface FeatureWarning {
  feature: string;
  message: string;
}

export interface SheetDimensions {
  name: string;
  rows: number;
  columns: number;
}

export interface WorkbookCell {
  address: string;
  value: string;
  formula?: string;
  formulaValueStatus?: 'cached' | 'unavailable';
  style?: CellStyle;
}

export interface CellStyle {
  bold?: boolean;
  italic?: boolean;
  fontFamily?: string;
  fontSize?: number;
  fontColor?: string;
  fillColor?: string;
  numberFormat?: string;
}

export type CellFormat = CellStyle;

export interface WorkbookRange {
  sheet: string;
  ref: string;
  rows: WorkbookCell[][];
  merges?: string[];
  validations?: DataValidation[];
  conditionalFormatting?: ConditionalFormat[];
  conditionalRules?: EditableConditionalRule[];
  tables?: TableInfo[];
  hiddenRows?: number[];
}

export interface DataValidation {
  rangeList?: { sheet: string; range: string; options: string[] };
  namedList?: { name: string; sheet: string; range: string; options: string[] };
  range: string;
  type: string;
  operator?: string;
  formula1?: string;
  formula2?: string;
  allowBlank?: boolean;
  showDropDown?: boolean;
  showErrorMessage?: boolean;
  error?: string;
  errorTitle?: string;
  showInputMessage?: boolean;
  prompt?: string;
  promptTitle?: string;
  date1904?: boolean;
}

export interface ConditionalFormat {
  range: string;
  priority?: number;
  stopIfTrue?: boolean;
  type: string;
  criteria?: string;
  value?: string;
  minType?: string;
  midType?: string;
  maxType?: string;
  minValue?: string;
  midValue?: string;
  maxValue?: string;
  minColor?: string;
  midColor?: string;
  maxColor?: string;
  barColor?: string;
  barOnly?: boolean;
  barSolid?: boolean;
  aboveAverage?: boolean;
  percent?: boolean;
  style?: CellStyle;
}

export interface SheetObjects {
  sheet: string;
  images?: SheetImage[];
  charts?: SheetChart[];
  truncated?: boolean;
}

export interface SheetImage {
  id: string;
  name?: string;
  altText?: string;
  mimeType: string;
  data: string;
  row: number;
  column: number;
  offsetX?: number;
  offsetY?: number;
  width: number;
  height: number;
}

export interface SheetChart {
  id: string;
  title?: string;
  type: 'bar' | 'line' | 'pie' | 'doughnut' | 'area';
  row: number;
  column: number;
  offsetX?: number;
  offsetY?: number;
  width: number;
  height: number;
  series: ChartSeries[];
}

export interface ChartSeries {
  name?: string;
  categories: string[];
  values: number[];
  sourceIndex?: number;
  categoryRange?: string;
  valueRange?: string;
}

interface CellOperation {
  sheet: string;
  cell: string;
}

export interface CellInput {
  value?: unknown;
  formula?: string;
}

export interface CellChange extends CellInput {
  cell: string;
}

interface RangeOperation {
  sheet: string;
  range: string;
}

export type WorksheetOperation =
  | { type: 'add_sheet' | 'delete_sheet'; sheet: string }
  | { type: 'rename_sheet'; sheet: string; newName: string };

export function isWorksheetOperation(operation: WorkbookOperation): operation is WorksheetOperation {
  return operation.type === 'add_sheet' || operation.type === 'rename_sheet' || operation.type === 'delete_sheet';
}

export type ValidationRule =
  | { type: 'list'; options?: string[]; sourceRange?: string; sourceName?: string; allowBlank: boolean }
  | { type: 'whole' | 'decimal'; operator: string; minimum?: number; maximum?: number; minimumCell?: string; maximumCell?: string; allowBlank: boolean };

export type ValidationOperation =
  | (RangeOperation & { type: 'set_data_validation'; validation: ValidationRule })
  | (RangeOperation & { type: 'delete_data_validation' });
export interface ConditionalRule {
  priority?: number;
  operator: string;
  minimum?: number;
  maximum?: number;
  minimumCell?: string;
  maximumCell?: string;
  fill: string;
}
export interface EditableConditionalRule extends ConditionalRule {
  range: string;
  existingPriority: number;
}
export type ConditionalOperation =
  | { type: 'set_conditional_format'; sheet: string; range: string; rulePriority?: number; conditional: ConditionalRule }
  | { type: 'delete_conditional_format'; sheet: string; range: string; rulePriority: number };
export type RefreshPivotOperation = { type: 'refresh_pivot'; sheet: string };
export type PivotFields = { rows: number; columns: number; values: number; filter?: number; aggregate: 'sum' | 'count' };
export type PivotReport = { id: string; revision: number; sourceSheet: string; sourceRange: string; sourceTable?: string; fields: string[]; pivot: PivotFields & { outputSheet: string } };
export type ConfigurePivotOperation = { type: 'configure_pivot'; sheet: string; pivot: PivotFields };
export type CreatePivotOperation = { type: 'create_pivot'; sheet: string; pivot: PivotFields & { outputSheet: string } } & ({ range: string } | { tableName: string });
export type ChartSource = { nameCell?: string; categoryRange: string; valueRange: string };
export type WorkbookChartOperation =
  | { type: 'add_chart'; sheet: string; cell: string; title?: string; chart: { kind: 'col' | 'line' | 'pie'; series: ChartSource[] } }
  | { type: 'set_chart_series'; sheet: string; cell: string; objectId: string; chartSeriesIndex: number; chart: { series: [ChartSource] } };
export type AddWorkbookImageOperation = { type: 'add_image'; sheet: string; cell: string; imageBase64: string };
export interface TableFilter {
  column: number;
  values: string[];
}
export interface TableInfo {
  name: string;
  range: string;
  style?: string;
  filterable?: boolean;
  filter?: TableFilter;
}
export type TableManagementOperation =
  | { type: "resize_table"; sheet: string; tableName: string; range: string }
  | { type: "sort_table"; sheet: string; tableName: string; tableSort: { column: number; descending: boolean } };
export type TableFilterOperation =
  | { type: 'set_table_filter'; sheet: string; tableName: string; tableFilter: TableFilter }
  | { type: 'clear_table_filter'; sheet: string; tableName: string };

export type CreateTableOperation = { type: 'create_table'; sheet: string; range: string; tableName: string; tableAutoFilter: boolean };
export type RuleOperation = ValidationOperation | ConditionalOperation;


export type WorkbookOperation =
  | WorksheetOperation
  | RuleOperation
  | CreateTableOperation
  | WorkbookChartOperation
  | AddWorkbookImageOperation
  | CreatePivotOperation
  | RefreshPivotOperation
  | ConfigurePivotOperation
  | TableFilterOperation
  | TableManagementOperation
  | (CellOperation & { type: 'set_cell'; value: unknown })
  | (CellOperation & { type: 'set_formula'; formula: string })
  | (RangeOperation & { type: 'paste_range'; cells: CellInput[][] })
  | (RangeOperation & { type: 'set_format'; format: CellFormat })
  | (RangeOperation & { type: 'merge_cells' | 'unmerge_cells' })
  | { type: 'insert_rows' | 'delete_rows' | 'insert_columns' | 'delete_columns'; sheet: string; index: number; count: number }
  | {
      type: 'set_image' | 'set_chart';
      sheet: string;
      objectId: string;
      cell: string;
      targetCell: string;
      offsetX: number;
      offsetY: number;
      width: number;
      height: number;
      title?: string;
    }
  | { type: 'delete_image' | 'delete_chart'; sheet: string; objectId: string; cell: string };

interface EventBase {
  sequence: number;
  revision: number;
  actor: string;
  canUndo?: boolean;
  canRedo?: boolean;
}

export type WorkbookEvent =
  | (EventBase & {
      type: 'workbook.reload';
      state: 'undo' | 'redo' | 'objects' | 'worksheets' | 'rules' | 'tables' | 'resync';
    })
  | (EventBase & {
      type: 'presence.update';
      sheet: string;
      range: string;
      state?: 'selecting' | 'editing' | 'idle';
    })
  | (EventBase & {
      type: 'cell.typing';
      sheet: string;
      cell: string;
      text?: string;
    })
  | (EventBase & {
      type: 'cell.commit';
      sheet: string;
      cell: string;
      text?: string;
      cells?: CellChange[];
    })
  | (EventBase & {
      type: 'range.commit';
      sheet: string;
      range: string;
      cells: CellChange[];
    })
  | (EventBase & {
      type: 'range.format';
      sheet: string;
      range: string;
      format: CellFormat;
    })
  | (EventBase & {
      type: 'range.merge_cells' | 'range.unmerge_cells';
      sheet: string;
      range: string;
    })
  | (EventBase & {
      type: 'sheet.insert_rows' | 'sheet.delete_rows' | 'sheet.insert_columns' | 'sheet.delete_columns';
      sheet: string;
      index: number;
      count: number;
    });

export interface CellEdit {
  validationChoice?: boolean;
  sheet: string;
  cell: string;
  value: unknown;
  formula?: string;
}

export interface RangeEdit {
  sheet: string;
  range: string;
  cells: CellInput[][];
}

export interface SelectionChange {
  sheet: string;
  range: string;
  state: 'selecting' | 'editing' | 'idle';
}

export interface ViewportChange {
  sheet: string;
  row: number;
  column: number;
}

export type HistoryDirection = 'undo' | 'redo';
