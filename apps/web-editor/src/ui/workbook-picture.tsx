import { For, Show, createSignal } from 'solid-js';
import type { AddWorkbookImageOperation } from '../contracts';
import { t } from '../i18n';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { ruleField, ruleProblem } from './workbook-rule-fields';

export interface WorkbookPictureActions {
  target(): { sheets: string[]; sheet: string; range: string };
  create(operation: AddWorkbookImageOperation): Promise<void>;
}

export function WorkbookPicture(props: { actions: WorkbookPictureActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  let picker!: HTMLInputElement;
  const [target, setTarget] = createSignal<ReturnType<WorkbookPictureActions['target']>>();
  const [sheet, setSheet] = createSignal('');
  const [cell, setCell] = createSignal('');
  const [busy, setBusy] = createSignal(false);
  const [saved, setSaved] = createSignal(false);
  const [error, setError] = createSignal('');

  const open = () => {
    const selection = props.actions.target();
    setTarget(selection);
    setSheet(selection.sheet);
    setCell(selection.range.split(':')[0] ?? 'A1');
    picker.value = '';
    setSaved(false);
    setError('');
    dialog.showModal();
  };
  const submit = async () => {
    const file = picker.files?.[0];
    if (busy() || saved() || !file) return;
    if (!file.size || file.size > 512 * 1024) {
      setError(t('workbookPictureInvalid'));
      return;
    }
    setBusy(true);
    setError('');
    try {
      const bytes = new Uint8Array(await file.arrayBuffer());
      let binary = '';
      for (let offset = 0; offset < bytes.length; offset += 8192) {
        binary += String.fromCharCode(...bytes.subarray(offset, offset + 8192));
      }
      await props.actions.create({ type: 'add_image', sheet: sheet(), cell: cell().trim(), imageBase64: btoa(binary) });
      setSaved(true);
    } catch (cause) {
      setError(ruleProblem(cause));
    } finally {
      setBusy(false);
    }
  };
  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('workbookPictureInsert')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-picture-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void submit(); }}>
        <h2 id="workbook-picture-title" class="text-lg font-semibold">{t('workbookPictureInsert')}</h2>
        <p class="text-sm text-slate-700">{t('workbookPictureHelp')}</p>
        <fieldset class="grid gap-3 sm:grid-cols-2" disabled={busy() || saved()}>
          <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
            <select class={ruleField} value={sheet()} onChange={event => setSheet(event.currentTarget.value)}>
              <For each={target()?.sheets}>{value => <option value={value}>{value}</option>}</For>
            </select>
          </label>
          <label class="grid gap-1 text-sm">{t('workbookPictureCell')}
            <input class={ruleField} required value={cell()} onInput={event => setCell(event.currentTarget.value)}/>
          </label>
          <label class="grid min-w-0 gap-1 text-sm sm:col-span-2">{t('workbookPictureFile')}
            <input ref={picker} class={ruleField} autofocus type="file" accept="image/png,image/jpeg" required/>
          </label>
        </fieldset>
        <Show when={error()}>{message => <p role="alert" class="text-sm text-red-700">{message()}</p>}</Show>
        <Show when={saved()}><p role="status" class="text-sm">{t('workbookPictureSaved')}</p></Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="submit" class={buttonClass} disabled={busy() || saved()}>{t(busy() ? 'workbookRuleBusy' : 'workbookPictureInsert')}</button>
        </div>
      </form>
    </dialog>
  </>;
}
