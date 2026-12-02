import { For, Show, createSignal, onCleanup } from 'solid-js';
import { z } from 'zod';
import { t } from '../i18n';
import type { DocumentCheckpoint } from '../transport/document-files';
import { buttonClass, primaryButtonClass, quietButtonClass } from './editor-chrome';

const paperNames: Record<number, string> = { 1: 'US Letter', 5: 'US Legal', 8: 'A3', 9: 'A4', 11: 'A5' };
const planSchema = z.object({
  sheets: z.array(z.object({
    name: z.string(), area: z.string(), titles: z.string(), paper: z.number(),
    orientation: z.string(), scale: z.number().optional(), fitWidth: z.number().optional(), fitHeight: z.number().optional(),
  })),
  hasFormulas: z.boolean(),
  hasDrawings: z.boolean(),
});

const printMessages = {
  docx: { title: 'docxPrintTitle', detail: 'docxPrintCommitted', unavailable: 'docxPrintUnavailable', unsupported: 'presentationPrintUnsupported', failed: 'docxPrintFailed' },
  pptx: { title: 'presentationPrint', detail: 'presentationPrintCommitted', unavailable: 'presentationPrintUnavailable', unsupported: 'presentationPrintUnsupported', failed: 'workbookPrintFailed' },
  xlsx: { title: 'workbookPrint', detail: 'workbookPrintCommitted', unavailable: 'workbookPrintUnavailable', unsupported: 'workbookPrintUnsupported', failed: 'workbookPrintFailed' },
} as const;

export function OfficePrint(props: {
  checkpoint: () => DocumentCheckpoint | undefined; disabled: boolean; format: keyof typeof printMessages; onBrowserPrint?: () => void;
}) {
  const hasPrintPlan = props.format === 'xlsx';
  const messages = printMessages[props.format];
  const title = () => t(messages.title);
  const [target, setTarget] = createSignal<DocumentCheckpoint>();
  const [plan, setPlan] = createSignal<z.infer<typeof planSchema>>();
  const [pdf, setPDF] = createSignal('');
  const [error, setError] = createSignal<'unsupported' | 'unavailable' | 'failed'>();
  const [busy, setBusy] = createSignal(false);
  let dialog: HTMLDialogElement | undefined;
  let opener: HTMLButtonElement | undefined;
  let controller: AbortController | undefined;
  const reset = () => {
    controller?.abort();
    controller = undefined;
    const oldURL = pdf();
    if (oldURL) URL.revokeObjectURL(oldURL);
    setPDF('');
    setBusy(false);
  };
  const close = () => {
    reset();
    dialog?.close();
    setTarget(undefined);
    opener?.focus();
  };
  onCleanup(reset);

  const request = async (path: 'print-plan' | 'print-pdf', checkpoint: DocumentCheckpoint) => {
    controller?.abort();
    const pending = new AbortController();
    controller = pending;
    setBusy(true);
    setError(undefined);
    try {
      const query = new URLSearchParams({ document: checkpoint.id });
      const response = await fetch(`/api/${props.format}/${path}?${query}`, {
        method: 'POST', credentials: 'same-origin', cache: 'no-store', redirect: 'error', signal: pending.signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sessionId: checkpoint.id, baseRevision: checkpoint.revision }),
      });
      if (pending.signal.aborted) return;
      if (!response.ok) {
        setError(response.status === 422 ? 'unsupported' : response.status === 503 ? 'unavailable' : 'failed');
        return;
      }
      if (response.headers.get('X-Document-ID') !== checkpoint.id || response.headers.get('X-Document-Revision') !== String(checkpoint.revision)) {
        setError('failed');
        return;
      }
      if (path === 'print-plan') {
        const result = planSchema.parse(await response.json());
        if (!pending.signal.aborted) setPlan(result);
      } else {
        const file = await response.blob();
        if (!pending.signal.aborted) {
          if (file.type !== 'application/pdf' || !file.size || file.size > 32 * 1024 * 1024) setError('failed');
          else {
            reset();
            setPDF(URL.createObjectURL(file));
          }
        }
      }
    } catch {
      if (!pending.signal.aborted) setError('failed');
    } finally {
      if (controller === pending) setBusy(false);
    }
  };

  const open = () => {
    const current = props.checkpoint();
    if (!current) return;
    reset();
    setTarget(current);
    setPlan(undefined);
    dialog?.showModal();
    if (hasPrintPlan) void request('print-plan', current);
    else setError(undefined);
  };

  const renderPDF = () => {
    const current = target();
    if (current) void request('print-pdf', current);
  };

  return <>
    <button ref={opener} type="button" class={quietButtonClass} disabled={props.disabled || !props.checkpoint()} onClick={open}>{title()}</button>
    <dialog ref={dialog} aria-labelledby="office-print-title" class="fixed inset-0 m-auto max-h-[85dvh] w-[min(36rem,92vw)] overflow-auto rounded-lg border border-slate-200 bg-white p-5 backdrop:bg-slate-900/40" onCancel={event => { event.preventDefault(); close(); }}>
      <Show when={target()}>
        <h2 id="office-print-title" class="font-semibold">{title()}</h2>
        <p class="mt-2 text-sm text-slate-700">{t(messages.detail)}</p>
        <Show when={plan()}>{current => <>
          <ul class="my-3 space-y-2">
            <For each={current().sheets}>{sheet => <li class="rounded-md border border-slate-200 p-3 text-sm">
              <p class="font-medium wrap-anywhere">{sheet.name}</p>
              <p class="mt-1 wrap-anywhere">{sheet.area || t('workbookPrintUsedArea')} · <Show when={paperNames[sheet.paper]}>{paper => <>{paper()} · </>}</Show>{sheet.orientation === 'landscape' ? t('workbookPrintLandscape') : t('workbookPrintPortrait')} · {sheet.scale !== undefined ? `${sheet.scale}%` : t('workbookPrintFit', { width: sheet.fitWidth || t('workbookPrintAuto'), height: sheet.fitHeight || t('workbookPrintAuto') })}</p>
              <Show when={sheet.titles}><p class="mt-1 wrap-anywhere text-slate-600">{t('workbookPrintRepeats', { range: sheet.titles })}</p></Show>
            </li>}</For>
          </ul>
          <Show when={current().hasFormulas}><p class="my-2 text-sm text-slate-700">{t('workbookPrintFormulas')}</p></Show>
          <Show when={current().hasDrawings}><p class="my-2 text-sm text-slate-700">{t('workbookPrintDrawings')}</p></Show>
        </>}</Show>
        <Show when={busy()}><p class="my-2 text-sm" role="status">{t('workbookPrintLoading')}</p></Show>
        <Show when={error()}>{reason => <p class="my-2 text-sm text-red-800" role="alert">{t(messages[reason()])}</p>}</Show>
        <div class="mt-3 flex flex-wrap justify-end gap-2">
          <button type="button" class={buttonClass} onClick={close}>{t('cancel')}</button>
          <Show when={props.onBrowserPrint}><button type="button" class={buttonClass} onClick={() => {
            close();
            props.onBrowserPrint?.();
          }}>{t('docxBrowserPrint')}</button></Show>
          <Show when={pdf()} fallback={<button type="button" class={primaryButtonClass} disabled={(hasPrintPlan && !plan()) || busy()} onClick={renderPDF}>{t('workbookPrintPrepare')}</button>}>{url => <>
            <a class={`${buttonClass} inline-flex items-center`} href={url()} target="_blank" rel="noopener">{t('workbookPrintPreview')}</a>
            <a class={`${primaryButtonClass} inline-flex items-center`} href={url()} download={(target()?.name ?? 'document').replace(/\.(?:xlsx|pptx|docx)$/i, '') + '.pdf'}>{t('workbookPrintDownload')}</a>
          </>}</Show>
        </div>
      </Show>
    </dialog>
  </>;
}
