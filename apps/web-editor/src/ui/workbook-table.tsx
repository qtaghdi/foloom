import { For, Show, createSignal } from 'solid-js';
import type { CreateTableOperation } from '../contracts';
import { t } from '../i18n';
import { buttonClass, quietButtonClass } from './editor-chrome';
import { ruleField, ruleProblem } from './workbook-rule-fields';

export interface TableActions {
  target(): { sheets: string[]; sheet: string; range: string };
  create(operation: CreateTableOperation): Promise<void>;
}

export function WorkbookTable(props: { actions: TableActions; disabled: boolean }) {
  let dialog!: HTMLDialogElement;
  const [sheets, setSheets] = createSignal<string[]>([]);
  const [sheet, setSheet] = createSignal('');
  const [range, setRange] = createSignal('');
  const [name, setName] = createSignal('');
  const [filter, setFilter] = createSignal(true);
  const [busy, setBusy] = createSignal(false);
  const [saved, setSaved] = createSignal(false);
  const [error, setError] = createSignal('');

  const open = () => {
    const target = props.actions.target();
    setSheets(target.sheets);
    setSheet(target.sheet);
    setRange(target.range);
    setName('');
    setFilter(true);
    setSaved(false);
    setError('');
    dialog.showModal();
  };
  const create = async () => {
    if (busy() || saved()) return;
    setBusy(true);
    setError('');
    try {
      await props.actions.create({ type: 'create_table', sheet: sheet(), range: range().trim(),
        tableName: name().trim(), tableAutoFilter: filter() });
      setSaved(true);
    } catch (cause) {
      setError(ruleProblem(cause));
    } finally {
      setBusy(false);
    }
  };
  return <>
    <button type="button" class={quietButtonClass} disabled={props.disabled} onClick={open}>{t('createWorkbookTable')}</button>
    <dialog ref={dialog} aria-labelledby="workbook-table-title" onCancel={event => { if (busy()) event.preventDefault(); }}
      class="m-auto max-h-[85dvh] w-[min(32rem,calc(100vw-1.5rem))] overflow-auto rounded-lg border border-slate-200 bg-white p-4 shadow-xl backdrop:bg-slate-900/30 sm:p-6">
      <form class="grid gap-3" onSubmit={event => { event.preventDefault(); void create(); }}>
        <h2 id="workbook-table-title" class="text-lg font-semibold">{t('createWorkbookTable')}</h2>
        <p class="text-sm text-slate-700">{t('workbookTableHeaders')}</p>
        <fieldset class="grid gap-3 sm:grid-cols-2" disabled={busy() || saved()}>
          <label class="grid gap-1 text-sm">{t('workbookRuleWorksheet')}
            <select class={ruleField} value={sheet()} onChange={event => setSheet(event.currentTarget.value)}>
              <For each={sheets()}>{value => <option value={value}>{value}</option>}</For>
            </select>
          </label>
          <label class="grid gap-1 text-sm">{t('workbookRuleRange')}
            <input autofocus required class={ruleField} value={range()} onInput={event => setRange(event.currentTarget.value)}/>
          </label>
          <label class="grid gap-1 text-sm">{t('workbookTableName')}
            <input required maxlength={255} class={ruleField} value={name()} onInput={event => setName(event.currentTarget.value)}/>
          </label>
          <label class="flex min-h-10 items-center gap-2 self-end text-sm">
            <input type="checkbox" checked={filter()} onChange={event => setFilter(event.currentTarget.checked)}/> {t('workbookTableFilter')}
          </label>
        </fieldset>
        <Show when={error()}>{text => <p role="alert" class="text-sm text-red-700">{text()}</p>}</Show>
        <Show when={saved()}><p role="status" class="text-sm text-slate-700">{t('workbookTableSaved')}</p></Show>
        <div class="flex flex-wrap justify-end gap-2">
          <button type="button" class={quietButtonClass} disabled={busy()} onClick={() => dialog.close()}>{t('workbookRuleClose')}</button>
          <button type="submit" class={buttonClass} disabled={busy() || saved()}>{t(busy() ? 'workbookRuleBusy' : 'createWorkbookTable')}</button>
        </div>
      </form>
    </dialog>
  </>;
}
