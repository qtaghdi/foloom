import { confirmSavedDocument, downloadSavedDocument, type DocumentCheckpoint } from './document-files';
import { documentEvents } from './document-events';
import { scopedDocumentURL } from './document-scope';
import type { z } from 'zod';

import type { HistoryDirection, SelectionChange, WorkbookEvent, WorkbookOperation, WorkbookSnapshot } from '../contracts';
import {
  searchResultSchema,
  applyResponseSchema,
  errorResponseSchema,
  workbookEventSchema,
  workbookRangeSchema,
  pivotReportSchema,
  workbookSnapshotSchema,
  sheetObjectsSchema,
} from './schemas';
import { WorkbookRequestError, type EventSubscription, type WorkbookClient } from './workbook-client';

async function requestJSON<T>(url: string, schema: z.ZodType<T>, init?: RequestInit): Promise<T> {
  const response = await fetch(scopedDocumentURL(url), init);
  const body: unknown = await response.json();
  if (!response.ok) {
    const parsedError = errorResponseSchema.safeParse(body);
    const error = parsedError.success ? parsedError.data : undefined;
    throw new WorkbookRequestError(error?.error ?? response.statusText, response.status, error?.code);
  }
  return schema.parse(body);
}

export class HTTPWorkbookClient implements WorkbookClient {
  async confirmSave(checkpoint: DocumentCheckpoint) { await confirmSavedDocument(checkpoint); }
  async download(checkpoint: DocumentCheckpoint) { return downloadSavedDocument(checkpoint, 'xlsx'); }
  async connect(): Promise<void> {}

  async search(query: string) {
    const params = new URLSearchParams({ query });
    return requestJSON(`/api/search?${params}`, searchResultSchema);
  }

  async getWorkbook() {
    return requestJSON('/api/workbook', workbookSnapshotSchema);
  }

  async readRange(sheet: string, range: string) {
    const query = new URLSearchParams({ sheet, range });
    return requestJSON(`/api/range?${query.toString()}`, workbookRangeSchema);
  }

  async readPivot(sheet: string) {
    const query = new URLSearchParams({ sheet });
    return requestJSON(`/api/pivot?${query}`, pivotReportSchema);
  }

  async readSheetObjects(sheet: string) {
    const query = new URLSearchParams({ sheet });
    return requestJSON(`/api/sheet-objects?${query.toString()}`, sheetObjectsSchema);
  }

  async applyOperations(baseRevision: number, operations: WorkbookOperation[]) {
    return requestJSON('/api/operations', applyResponseSchema, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ baseRevision, operations }),
    });
  }

  async restoreHistory(baseRevision: number, direction: HistoryDirection) {
    return requestJSON(`/api/history/${direction}`, applyResponseSchema, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ baseRevision }),
    });
  }

  async updatePresence(selection: SelectionChange): Promise<void> {
    const response = await fetch(scopedDocumentURL('/api/presence'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(selection),
    });
    if (!response.ok) {
      const body: unknown = await response.json();
      const parsedError = errorResponseSchema.safeParse(body);
      throw new Error(parsedError.success ? parsedError.data.error : response.statusText);
    }
  }

  subscribe(onEvent: (event: WorkbookEvent) => void, checkpoint: WorkbookSnapshot): EventSubscription {
    const query = new URLSearchParams({ after: String(checkpoint.sequence), session: checkpoint.id });
    const source = documentEvents(scopedDocumentURL(`/api/events?${query}`));
    let onerror: ((error: unknown) => void) | null = null;
    source.addEventListener('workbook', (message) => {
      try {
        onEvent(workbookEventSchema.parse(JSON.parse(message.data) as unknown));
      } catch (error) {
        onerror?.(error);
      }
    });
    source.onerror = (error) => onerror?.(error);
    return {
      get onerror() { return onerror; },
      set onerror(handler) { onerror = handler; },
      close: () => source.close(),
    };
  }
}
