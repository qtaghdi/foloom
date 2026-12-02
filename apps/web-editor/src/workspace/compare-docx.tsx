import { For, Show, createSignal } from 'solid-js';
import { z } from 'zod';
import { localizeMessage, t } from '../i18n';
import { buttonClass, primaryButtonClass, quietButtonClass } from '../ui/editor-chrome';
import { documentName, uniqueDocumentName } from './document-names';

const comparisonRange = z.object({ start: z.number().int().positive(), end: z.number().int().positive() });
export const comparisonReport = z.object({
  changed: z.number().int().nonnegative(),
  skipped: z.array(z.object({
    original: comparisonRange.optional(),
    revised: comparisonRange.optional(),
    reason: z.enum(['ambiguous', 'unsupported']),
  })).max(2000),
});
type Report = z.infer<typeof comparisonReport>;

export function CompareDOCX(props: {
  documents: { id: string; name: string }[];
  names: string[];
  active: string;
  busy: boolean;
  disabled: boolean;
  error: string;
  onOpen: () => void;
  onHiddenOpener: () => void;
  onCompare: (original: string, revised: string, name: string) => Promise<Report | undefined>;
}) {
  const [open, setOpen] = createSignal(false);
  const [original, setOriginal] = createSignal('');
  const [revised, setRevised] = createSignal('');
  const [name, setName] = createSignal('');
  const [report, setReport] = createSignal<Report>();
  let dialog: HTMLDialogElement | undefined;
  let opener!: HTMLButtonElement;
  let resultTitle: HTMLHeadingElement | undefined;
  const normalized = () => documentName(name(), 'docx');
  const nameError = () => {
    if (!normalized()) return t('documentNameInvalid', { format: 'DOCX' });
    return props.names.some(existing => existing.normalize('NFC').toLowerCase() === normalized()?.toLowerCase()) ? t('documentNameTaken') : '';
  };
  const close = () => {
    dialog?.close();
    setOpen(false);
    if (report() || !opener.getClientRects().length) props.onHiddenOpener();
    else opener.focus({ preventScroll: true });
  };
  const show = () => {
    props.onOpen();
    setReport(undefined);
    const first = props.documents.find(file => file.id === props.active) ?? props.documents[0];
    setOriginal(first?.id ?? '');
    setRevised(props.documents.find(file => file.id !== first?.id)?.id ?? '');
    setName(uniqueDocumentName(t('docxReviewCopyName'), props.names, 'docx'));
    setOpen(true);
    queueMicrotask(() => dialog?.showModal());
  };
  const submit = async () => {
    const validName = normalized();
    if (!validName || nameError() || !original() || !revised() || original() === revised() || props.busy) return;
    const result = await props.onCompare(original(), revised(), validName);
    if (!result || !open()) return;
    setReport(result);
    queueMicrotask(() => resultTitle?.focus());
  };
  const rangeText = (range: z.infer<typeof comparisonRange>) => range.start === range.end ? String(range.start) : `${range.start}–${range.end}`;

  return <>
    <button ref={opener} id="workspace-compare-docx" type="button" class={buttonClass} disabled={props.disabled} onClick={show}>{t('compareDOCX')}</button>
    <Show when={open()}>
      <dialog ref={dialog} aria-label={t('compareDOCX')} class="fixed inset-0 m-auto max-h-[85vh] w-[min(30rem,90vw)] overflow-y-auto rounded-xl border border-slate-200 bg-white p-5 text-slate-900 shadow-xl backdrop:bg-slate-900/40" onCancel={event => {
        event.preventDefault();
        if (!props.busy) close();
      }}>
        <Show when={report()} fallback={<>
          <h2 class="font-semibold">{t('compareDOCX')}</h2>
          <p class="mt-2 text-sm leading-6 text-slate-600">{t('compareDOCXHint')}</p>
          <form class="mt-4 space-y-3" onSubmit={event => { event.preventDefault(); void submit(); }}>
            <label class="block text-sm">{t('compareOriginalDOCX')}
              <select class="mt-1 block min-h-11 w-full rounded-md border border-slate-300 px-3" value={original()} disabled={props.busy} onChange={event => setOriginal(event.currentTarget.value)}>
                <For each={props.documents}>{item => <option value={item.id} selected={original() === item.id}>{item.name}</option>}</For>
              </select>
            </label>
            <label class="block text-sm">{t('compareRevisedDOCX')}
              <select class="mt-1 block min-h-11 w-full rounded-md border border-slate-300 px-3" value={revised()} disabled={props.busy} onChange={event => setRevised(event.currentTarget.value)}>
                <For each={props.documents}>{item => <option value={item.id} selected={revised() === item.id}>{item.name}</option>}</For>
              </select>
            </label>
            <label class="block text-sm">{t('documentName')}
              <input class="mt-1 block min-h-11 w-full rounded-md border border-slate-300 px-3" value={name()} maxLength={240} disabled={props.busy} aria-invalid={Boolean(nameError())} aria-describedby="comparison-name-error" onInput={event => setName(event.currentTarget.value)}/>
            </label>
            <p id="comparison-name-error" class="text-xs text-red-700">{nameError()}</p>
            <Show when={props.error}><p role="alert" class="text-sm text-red-700">{localizeMessage(props.error)}</p></Show>
            <div class="flex flex-wrap justify-end gap-2">
              <button class={quietButtonClass} type="button" disabled={props.busy} onClick={close}>{t('cancel')}</button>
              <button class={primaryButtonClass} type="submit" disabled={props.busy || original() === revised() || Boolean(nameError())}>{props.busy ? t('opening') : t('createDOCXReviewCopy')}</button>
            </div>
          </form>
        </>}>{summary => <>
          <h2 ref={resultTitle} tabindex={-1} class="font-semibold">{t('docxComparisonResult', { count: summary().changed })}</h2>
          <Show when={summary().skipped.length}>
            <p class="mt-3 text-sm text-slate-600">{t('docxComparisonSkipped')}</p>
            <ul class="mt-2 list-disc space-y-1 pl-5 text-sm">
              <For each={summary().skipped}>{item => <li>
                <Show when={item.original}>{range => <>{t('compareOriginalDOCX')} {rangeText(range())} · </>}</Show>
                <Show when={item.revised}>{range => <>{t('compareRevisedDOCX')} {rangeText(range())} · </>}</Show>
                {t(item.reason === 'ambiguous' ? 'docxComparisonAmbiguous' : 'docxComparisonUnsupported')}
              </li>}</For>
            </ul>
          </Show>
          <button class={`${primaryButtonClass} mt-4`} type="button" onClick={close}>{t('openDOCXReviewCopy')}</button>
        </>}</Show>
      </dialog>
    </Show>
  </>;
}
