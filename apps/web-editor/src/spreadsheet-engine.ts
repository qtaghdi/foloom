import type { HistoryContentChange } from './spreadsheet/history-content';
import type {
  CellEdit,
  RangeEdit,
  SelectionChange,
  WorkbookEvent,
  WorkbookOperation,
  WorkbookRange,
  WorkbookSnapshot,
  WorkbookCell,
  ViewportChange,
  HistoryDirection,
  SheetObjects,
} from './contracts';

export interface SpreadsheetEngine {
  finishEditing?(): Promise<void>;
  setHistoryBusy?(busy: boolean): void;
  locateRange?(target: SelectionChange): boolean;
  setHistoryState?(canUndo: boolean, canRedo: boolean): void;
  initialize(snapshot: WorkbookSnapshot, ranges: WorkbookRange[], objects: SheetObjects[]): void;
  applyHistoryCells?(changes: HistoryContentChange[]): boolean;
  restoreRejectedCell?(sheet: string, cell: WorkbookCell): boolean;
  replaceWorkbook(snapshot: WorkbookSnapshot, ranges: WorkbookRange[], objects: SheetObjects[]): void;
  onCellEdit(listener: (edit: CellEdit) => void): void;
  onRangeEdit(listener: (edit: RangeEdit) => void): void;
  onSelectionChange(listener: (selection: SelectionChange) => void): void;
  onOperation(listener: (operation: WorkbookOperation, additional?: WorkbookOperation[]) => void): void;
  onViewportChange(listener: (viewport: ViewportChange) => void): void;
  onHistoryAction(listener: (direction: HistoryDirection) => void): void;
  applyRange(range: WorkbookRange): void;
  applyRemoteEvent(event: WorkbookEvent): void;
  dispose(): void;
}
