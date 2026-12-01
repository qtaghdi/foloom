import { createSignal, Show } from 'solid-js';
import { t, localizeMessage, type MessageKey } from '../i18n';
import { buttonClass, primaryButtonClass, quietButtonClass } from '../ui/editor-chrome';
import { documentName, uniqueDocumentName, type CreatedDocumentKind } from './document-names';

type Props = {
  kind?: CreatedDocumentKind;
  names: string[];
  copy?: boolean;
  onOpen: () => void;
  onHiddenOpener: () => void;
  busy: boolean;
  disabled: boolean;
  error: string;
  onCreate: (name: string) => Promise<boolean>;
};

const labels = {
  docx: { title: 'newDOCX', hint: 'newDOCXHint', defaultName: 'untitledDOCX' },
  xlsx: { title: 'newXLSX', hint: 'newXLSXHint', defaultName: 'untitledXLSX' },
  pptx: { title: 'newPPTX', hint: 'newPPTXHint', defaultName: 'untitledPPTX' },
  copy: { title: 'copySavedDOCX', hint: 'copySavedDOCXHint', defaultName: 'untitledDOCXCopy' },
} satisfies Record<CreatedDocumentKind | 'copy', Record<'title' | 'hint' | 'defaultName', MessageKey>>;

export function CreateDocument(props: Props) {
  const [open, setOpen] = createSignal(false);
  const [name, setName] = createSignal('');
  let dialog: HTMLDialogElement | undefined;
  let opener!: HTMLButtonElement;
  const kind = () => props.kind ?? 'docx';
  const dialogLabels = () => labels[props.copy ? 'copy' : kind()];
  const buttonID = () => props.copy ? 'workspace-copy-docx' : `workspace-new-${kind()}`;
  const helpID = () => `${buttonID()}-name-help`;
  const title = () => t(dialogLabels().title);
  const normalized = () => documentName(name(), kind());
  const duplicate = () => props.names.some(existing => existing.normalize('NFC').toLowerCase() === normalized()?.toLowerCase());
  const message = () => {
    if (!normalized()) return t('documentNameInvalid', { format: kind().toUpperCase() });
    return duplicate() ? t('documentNameTaken') : '';
  };
  const close = () => {
    dialog?.close();
    setOpen(false);
    if (opener.getClientRects().length) opener.focus({ preventScroll: true });
    else props.onHiddenOpener();
  };
  const show = () => {
    props.onOpen();
    setName(uniqueDocumentName(t(dialogLabels().defaultName), props.names, kind()));
    setOpen(true);
    queueMicrotask(() => dialog?.showModal());
  };
  const create = async () => {
    const value = normalized();
    if (!value || message() || props.busy) return;
    if (await props.onCreate(value)) close();
  };
  return <>
    <button ref={opener} id={buttonID()} type="button" class={buttonClass} disabled={props.disabled} onClick={show}>{title()}</button>
    <Show when={open()}>
      <dialog ref={dialog} aria-label={title()} class="fixed inset-0 m-auto max-h-[85vh] w-[min(28rem,90vw)] overflow-y-auto rounded-xl border border-slate-200 bg-white p-5 text-slate-900 shadow-xl backdrop:bg-slate-900/40" onCancel={event => {
        event.preventDefault();
        if (!props.busy) close();
      }}>
        <h2 class="font-semibold">{title()}</h2>
        <p class="mt-2 text-sm leading-6 text-slate-600">{t(dialogLabels().hint)}</p>
        <form class="mt-4 space-y-3" onSubmit={event => { event.preventDefault(); void create(); }}>
          <label class="block text-sm">{t('documentName')}
            <input aria-label={t('documentName')} aria-invalid={Boolean(message())} aria-describedby={helpID()} value={name()} maxLength={240} disabled={props.busy}
              class="mt-1 block min-h-11 w-full rounded-md border border-slate-300 px-3 py-2 outline-teal-700 focus-visible:outline-2" onInput={event => setName(event.currentTarget.value)}/>
          </label>
          <p id={helpID()} class="wrap-anywhere text-xs leading-5" classList={{ 'text-red-700': Boolean(message()), 'text-slate-600': !message() }}>{message() || `${t('createdFileName')}: ${normalized()}`}</p>
          <Show when={props.error}><p role="alert" class="text-sm text-red-700">{localizeMessage(props.error)}</p></Show>
          <div class="flex flex-wrap justify-end gap-2">
            <button class={quietButtonClass} type="button" disabled={props.busy} onClick={close}>{t('cancel')}</button>
            <button class={primaryButtonClass} type="submit" disabled={props.busy || Boolean(message())}>{props.busy ? t('opening') : t(props.copy ? 'createDOCXCopy' : 'createDocument')}</button>
          </div>
        </form>
      </dialog>
    </Show>
  </>;
}
