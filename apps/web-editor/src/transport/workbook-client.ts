import type { DownloadedFile, DocumentCheckpoint } from './document-files';
import type {
  SelectionChange,
  WorkbookEvent,
  WorkbookOperation,
  WorkbookRange,
  WorkbookSnapshot,
  HistoryDirection,
  SheetObjects,
  PivotReport,
} from '../contracts';

export class WorkbookRequestError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string) { super(message); }
}

export interface ApplyResponse {
  workbook: WorkbookSnapshot;
  applied: number;
}

export interface EventSubscription {
  onerror: ((error: unknown) => void) | null;
  close(): void;
}

export interface WorkbookClient {
  search?(query: string): Promise<{ id: string; revision: number; truncated: boolean; hits: { sheet: string; cell: string; text: string }[] }>;
  confirmSave?(checkpoint: DocumentCheckpoint): Promise<void>;
  download?(checkpoint: DocumentCheckpoint): Promise<DownloadedFile>;
  connect(): Promise<void>;
  getWorkbook(): Promise<WorkbookSnapshot>;
  readRange(sheet: string, range: string): Promise<WorkbookRange>;
  readPivot(sheet: string): Promise<PivotReport>;
  readSheetObjects(sheet: string): Promise<SheetObjects>;
  applyOperations(baseRevision: number, operations: WorkbookOperation[]): Promise<ApplyResponse>;
  restoreHistory(baseRevision: number, direction: HistoryDirection): Promise<ApplyResponse>;
  updatePresence(selection: SelectionChange): Promise<void>;
  subscribe(onEvent: (event: WorkbookEvent) => void, checkpoint: WorkbookSnapshot): EventSubscription;
}
