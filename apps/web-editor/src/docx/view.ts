import { source } from '../i18n';
import { batch, createSignal } from 'solid-js';
import { createActivityModel, type ActivityEntry } from '../ui/activity';
import type { DocumentChangePreview } from './paragraphs';
import type { DocumentView, HistoryControls } from './controller';
import type { Snapshot } from './contracts';

export interface DocumentViewState {
  composing?: boolean; history?: HistoryControls; snapshot?: Snapshot; message: string; status: 'pending' | 'committed' | 'failed' | 'conflicted';
  error: string; errorDetails?: string; validation: string; canSave: boolean; saving: boolean; loading: boolean;
}
export function createDocumentView() {
  const activity = createActivityModel();
  const [paragraphPreviews, setParagraphPreviews] = createSignal(new Map<string, DocumentChangePreview>());
  const recordActivity = (entry: ActivityEntry, preview?: DocumentChangePreview) => batch(() => {
    activity.record(entry);
    const visible = new Set(activity.entries().map(item => item.id));
    setParagraphPreviews(previous => {
      const current = new Map([...previous].filter(([id]) => id !== entry.id && visible.has(id)));
      if (preview) current.set(entry.id, preview);
      return current;
    });
  });
  const [state, setState] = createSignal<DocumentViewState>({ message: '연결 중', status: 'pending', error: '', validation: '', canSave: false, saving: false, loading: true });
  const patch = (update: Partial<DocumentViewState>) => setState((previous) => ({ ...previous, ...update }));
  const view: DocumentView = {
    activity: entry => recordActivity(entry),
    paragraphChange: recordActivity,
    composition: composing => patch({ composing }),
    history: history => patch({ history }),
    validation: (validation) => patch({ validation }),
    render: (snapshot) => batch(() => {
      const previous = state().snapshot;
      if (previous && previous.id !== snapshot.id) setParagraphPreviews(new Map());
      patch({ snapshot });
    }),
    status: (message, status) => patch({ message, status, saving: status === 'pending' && ['저장 중', source('checkingSave'), source('preparingDownload')].includes(message), loading: status === 'pending' && message === '문서를 불러오는 중' }),
    error: (error, errorDetails) => patch({ error, errorDetails }),
    canSave: (canSave) => patch({ canSave }),
  };
  return { state, view, activity, paragraphPreviews };
}
